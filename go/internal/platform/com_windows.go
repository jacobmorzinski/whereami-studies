//go:build amd64 || arm64

// Calling WinRT by hand. Go has no WinRT bindings, so this file does what
// Rust's windows crate and C#'s projection generate: load combase.dll, make
// HSTRINGs, and call COM methods through their vtables.
//
// A COM interface pointer points at a pointer to its vtable, an array of
// function pointers. Every WinRT interface starts with the same six slots:
//
//	0 QueryInterface  1 AddRef  2 Release                 (IUnknown)
//	3 GetIids  4 GetRuntimeClassName  5 GetTrustLevel     (IInspectable)
//
// and the interface's own methods follow from slot 6, in the order the
// Windows SDK headers declare them. Methods return an HRESULT (negative
// means failure) and hand results back through pointer out-parameters.

package platform

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"whereami/internal/model"
)

// comObj is the memory layout of any COM object: a vtable pointer first.
// Real ones live in Windows' memory; we only ever hold *comObj pointers to
// them. 64 slots is more than any interface here uses.
type comObj struct {
	vtbl *[64]uintptr
}

// call invokes method number slot on o, passing o as `this`, and returns the
// HRESULT.
//
// The directive below (the same one x/sys puts on windows.Proc.Call) tells
// the compiler that the uintptr arguments may be Go pointers converted at
// the call site: it moves what they point to onto the heap and keeps it
// alive until call returns, so the out-parameters stay valid.
//
//go:uintptrescapes
func (o *comObj) call(slot int, args ...uintptr) int32 {
	r1, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return int32(r1)
}

// release drops our reference. There's no garbage collector for COM objects.
func (o *comObj) release() {
	if o != nil {
		o.call(2)
	}
}

// queryInterface asks o for another of its interfaces. Release the result.
func (o *comObj) queryInterface(iid *windows.GUID) (*comObj, error) {
	var out *comObj
	if err := check(o.call(0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))); err != nil {
		return nil, err
	}
	return out, nil
}

// hresultError is a failed HRESULT. mapHRESULT turns it into a whereami
// error at the edge.
type hresultError int32

func (e hresultError) Error() string { return fmt.Sprintf("HRESULT 0x%08X", uint32(e)) }

// check turns a failure HRESULT into an error. S_OK (0) and S_FALSE (1) are
// both success.
func check(hr int32) error {
	if hr < 0 {
		return hresultError(hr)
	}
	return nil
}

const (
	hrAccessDenied   = hresultError(-2147024891) // 0x80070005 E_ACCESSDENIED
	hrTimeout        = hresultError(-2147023436) // 0x800705B4 HRESULT_FROM_WIN32(ERROR_TIMEOUT)
	hrRPCChangedMode = -2147417850               // 0x80010106 RPC_E_CHANGED_MODE
)

// mapHRESULT says which whereami error a failed HRESULT means (same mapping
// as the Rust, C# and Java ports). whereami's own errors pass through.
func mapHRESULT(err error) error {
	var hr hresultError
	if !errors.As(err, &hr) {
		return err
	}
	switch hr {
	case hrAccessDenied:
		return model.ErrPermissionDenied
	case hrTimeout:
		return model.ErrTimeout
	default:
		return fmt.Errorf("%w (%v)", model.ErrLocationUnavailable, hr)
	}
}

// IAsyncInfo: every WinRT async operation implements it.
var iidIAsyncInfo = mustGUID("{00000036-0000-0000-C000-000000000046}")

const (
	asyncInfoGetStatus    = 7
	asyncInfoGetErrorCode = 8
	asyncInfoCancel       = 9

	asyncStarted   = 0
	asyncCompleted = 1
	asyncCanceled  = 2
	asyncError     = 3

	pollInterval = 50 * time.Millisecond
)

// awaitAsync waits for a WinRT async operation by polling its
// IAsyncInfo.Status, as windows.zig and the Java port do. (The alternative,
// a Completed handler, would mean building a COM object in Go with its own
// vtable.) If the operation fails, its ErrorCode is the real HRESULT: that
// is how timeouts and permission errors arrive.
func awaitAsync(ctx context.Context, op *comObj) error {
	info, err := op.queryInterface(iidIAsyncInfo)
	if err != nil {
		return err
	}
	defer info.release()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		var status int32
		if err := check(info.call(asyncInfoGetStatus, uintptr(unsafe.Pointer(&status)))); err != nil {
			return err
		}
		switch status {
		case asyncCompleted:
			return nil
		case asyncCanceled:
			return model.ErrTimeout
		case asyncError:
			var code int32
			if err := check(info.call(asyncInfoGetErrorCode, uintptr(unsafe.Pointer(&code)))); err != nil {
				return err
			}
			return hresultError(code)
		}
		select {
		case <-ctx.Done():
			info.call(asyncInfoCancel)
			return model.ErrTimeout
		case <-ticker.C:
		}
	}
}

// The plain C functions WinRT starts from, exported by combase.dll. The DLL
// is loaded the first time one of them is called.
var (
	combase                    = windows.NewLazySystemDLL("combase.dll")
	procRoInitialize           = combase.NewProc("RoInitialize")
	procRoUninitialize         = combase.NewProc("RoUninitialize")
	procRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	procRoActivateInstance     = combase.NewProc("RoActivateInstance")
	procWindowsCreateString    = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString    = combase.NewProc("WindowsDeleteString")
)

const roInitMultithreaded = 1

// roInitialize joins this OS thread to the multithreaded apartment. The
// HRESULT is returned raw: S_FALSE and RPC_E_CHANGED_MODE need handling by
// the caller.
func roInitialize() int32 {
	r1, _, _ := procRoInitialize.Call(roInitMultithreaded)
	return int32(r1)
}

func roUninitialize() { procRoUninitialize.Call() }

// hstring is a WinRT string handle. Free it with deleteHString.
type hstring uintptr

func newHString(s string) (hstring, error) {
	u, err := windows.UTF16FromString(s) // includes the trailing NUL
	if err != nil {
		return 0, err
	}
	var h hstring
	r1, _, _ := procWindowsCreateString.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&h)))
	return h, check(int32(r1))
}

func deleteHString(h hstring) { procWindowsDeleteString.Call(uintptr(h)) }

// roGetActivationFactory gets a class's factory, where its static methods
// live, as interface iid.
func roGetActivationFactory(class hstring, iid *windows.GUID) (*comObj, error) {
	var out *comObj
	r1, _, _ := procRoGetActivationFactory.Call(uintptr(class), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	return out, check(int32(r1))
}

// roActivateInstance is `new Class()`: it returns the IInspectable.
func roActivateInstance(class hstring) (*comObj, error) {
	var out *comObj
	r1, _, _ := procRoActivateInstance.Call(uintptr(class), uintptr(unsafe.Pointer(&out)))
	return out, check(int32(r1))
}

func mustGUID(s string) *windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return &g
}
