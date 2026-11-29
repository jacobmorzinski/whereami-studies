//go:build !windows

// The stand-in for every OS without a backend yet. When Linux or macOS
// gets one, add native_linux.go / native_darwin.go and narrow the build line
// above (for example //go:build !windows && !linux).

package platform

import (
	"context"
	"runtime"

	"whereami/internal/model"
)

var osName = func() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}()

type unsupported struct{}

func native() Platform { return unsupported{} }

func (unsupported) GetLocation(context.Context) (model.Location, error) {
	return model.Location{}, model.ErrPlatformUnsupported
}

// ReverseGeocode finds no address, so --at still prints the coordinates.
func (unsupported) ReverseGeocode(float64, float64) (*model.Address, error) { return nil, nil }

func (unsupported) Geocode(string) (*model.GeocodeResult, error) {
	return nil, model.ErrPlatformUnsupported
}
