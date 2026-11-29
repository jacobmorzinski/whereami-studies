//go:build amd64 || arm64

// Windows backend: Windows.Devices.Geolocation.Geolocator, called by hand
// through the helpers in com_windows.go. It follows the Java port's
// WindowsPlatform.java and original/whereami/src/platform/windows.zig step
// by step, with one correction to the Zig code: it sets DesiredAccuracy to
// 0, which is PositionAccuracy.Default; High is 1.
//
// The _windows suffix in the file name is the build constraint: this file is
// compiled only when GOOS=windows. (A file named just windows.go would be
// built everywhere: the suffix needs the underscore.)

package platform

import (
	"context"
	"runtime"
	"time"
	"unsafe"

	"whereami/internal/model"
)

const osName = "windows"

const geolocatorClass = "Windows.Devices.Geolocation.Geolocator"

// Interface IDs, from the Windows SDK (and windows.zig).
var (
	iidIGeolocatorStatics          = mustGUID("{9A8E7571-2DF5-4591-9F87-EB5FD894E9B7}")
	iidIGeolocator                 = mustGUID("{A9C3BF62-4524-4989-8AA9-DE019D2E551F}")
	iidIAsyncOperationAccessStatus = mustGUID("{DE2B24D0-B726-57B1-A7C5-E5A13932B7DE}")
	iidIAsyncOperationGeoposition  = mustGUID("{EE73ECF0-099D-57E5-8407-5B32E5AF1CC4}")
)

// Vtable slots (0–5 are IUnknown and IInspectable; see com_windows.go).
const (
	staticsRequestAccessAsync                      = 6
	geolocatorPutDesiredAccuracy                   = 7
	geolocatorGetGeopositionAsyncWithAgeAndTimeout = 14
	asyncOperationGetResults                       = 8
	geopositionGetCoordinate                       = 6
	geocoordinateGetLatitude                       = 6
	geocoordinateGetLongitude                      = 7
	geocoordinateGetAccuracy                       = 9

	accessStatusAllowed  = 1
	positionAccuracyHigh = 1
)

type windowsPlatform struct{}

func native() Platform { return windowsPlatform{} }

// GetLocation bounds the whole request (access check and fix) by ctx.
func (windowsPlatform) GetLocation(ctx context.Context) (model.Location, error) {
	return Bounded(ctx, func() (model.Location, error) {
		loc, err := query(ctx)
		return loc, mapHRESULT(err)
	})
}

func query(ctx context.Context) (model.Location, error) {
	// COM keeps its apartment per OS thread, and the Go scheduler moves
	// goroutines between threads, so pin this goroutine to one.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	switch hr := roInitialize(); {
	case hr >= 0: // S_OK, or S_FALSE if already initialized: both need RoUninitialize
		defer roUninitialize()
	case hr == hrRPCChangedMode: // the thread already has another apartment; use it
	default:
		return model.Location{}, model.ErrLocationUnavailable
	}

	class, err := newHString(geolocatorClass)
	if err != nil {
		return model.Location{}, err
	}
	defer deleteHString(class)

	// 1. Ask for permission. Geolocator.RequestAccessAsync() is a static
	//    method, so it lives on the class's activation factory.
	statics, err := roGetActivationFactory(class, iidIGeolocatorStatics)
	if err != nil {
		return model.Location{}, err
	}
	defer statics.release()
	var accessAsync *comObj
	if err := check(statics.call(staticsRequestAccessAsync, uintptr(unsafe.Pointer(&accessAsync)))); err != nil {
		return model.Location{}, err
	}
	defer accessAsync.release()
	if err := awaitAsync(ctx, accessAsync); err != nil {
		return model.Location{}, err
	}
	accessOp, err := accessAsync.queryInterface(iidIAsyncOperationAccessStatus)
	if err != nil {
		return model.Location{}, err
	}
	defer accessOp.release()
	var status int32
	if err := check(accessOp.call(asyncOperationGetResults, uintptr(unsafe.Pointer(&status)))); err != nil {
		return model.Location{}, err
	}
	if status != accessStatusAllowed {
		return model.Location{}, model.ErrPermissionDenied
	}

	// 2. new Geolocator(), then DesiredAccuracy = High.
	inspectable, err := roActivateInstance(class)
	if err != nil {
		return model.Location{}, err
	}
	defer inspectable.release()
	geolocator, err := inspectable.queryInterface(iidIGeolocator)
	if err != nil {
		return model.Location{}, err
	}
	defer geolocator.release()
	if err := check(geolocator.call(geolocatorPutDesiredAccuracy, positionAccuracyHigh)); err != nil {
		return model.Location{}, err
	}

	// 3. GetGeopositionAsync(maximumAge: 0 = a fresh fix, timeout: the time
	//    left), and wait for it. TimeSpan is one int64 of 100 ns ticks, passed
	//    like an int64 (one register on amd64 and arm64).
	left := 10 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		left = time.Until(deadline)
	}
	if left <= 0 {
		return model.Location{}, model.ErrTimeout
	}
	var positionAsync *comObj
	if err := check(geolocator.call(geolocatorGetGeopositionAsyncWithAgeAndTimeout,
		0, uintptr(left/100), uintptr(unsafe.Pointer(&positionAsync)))); err != nil {
		return model.Location{}, err
	}
	defer positionAsync.release()
	if err := awaitAsync(ctx, positionAsync); err != nil {
		return model.Location{}, err
	}
	positionOp, err := positionAsync.queryInterface(iidIAsyncOperationGeoposition)
	if err != nil {
		return model.Location{}, err
	}
	defer positionOp.release()

	// 4. Read the result. GetResults and get_Coordinate return each class's
	//    default interface (IGeoposition, IGeocoordinate), so no
	//    QueryInterface is needed.
	var position, coordinate *comObj
	if err := check(positionOp.call(asyncOperationGetResults, uintptr(unsafe.Pointer(&position)))); err != nil {
		return model.Location{}, err
	}
	defer position.release()
	if err := check(position.call(geopositionGetCoordinate, uintptr(unsafe.Pointer(&coordinate)))); err != nil {
		return model.Location{}, err
	}
	defer coordinate.release()
	var loc model.Location
	for _, f := range []struct {
		slot int
		dst  *float64
	}{
		{geocoordinateGetLatitude, &loc.Latitude},
		{geocoordinateGetLongitude, &loc.Longitude},
		{geocoordinateGetAccuracy, &loc.Accuracy},
	} {
		if err := check(coordinate.call(f.slot, uintptr(unsafe.Pointer(f.dst)))); err != nil {
			return model.Location{}, err
		}
	}
	return loc, nil
}

// ReverseGeocode finds no address: Windows has no built-in geocoder
// (MapLocationFinder needs a Bing Maps key).
func (windowsPlatform) ReverseGeocode(float64, float64) (*model.Address, error) { return nil, nil }

func (windowsPlatform) Geocode(string) (*model.GeocodeResult, error) {
	return nil, model.ErrPlatformUnsupported
}
