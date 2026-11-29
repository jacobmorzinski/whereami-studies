// Windows backend. The _windows suffix in the file name is the build
// constraint: this file is compiled only when GOOS=windows. (A file named
// just windows.go would be built everywhere: the suffix needs the underscore.)

package platform

import (
	"context"

	"whereami/internal/model"
)

const osName = "windows"

type windowsPlatform struct{}

func native() Platform { return windowsPlatform{} }

// GetLocation is a stub until the WinRT Geolocator backend lands (Task 5).
func (windowsPlatform) GetLocation(context.Context) (model.Location, error) {
	return model.Location{}, model.ErrPlatformUnsupported
}

// ReverseGeocode finds no address: Windows has no built-in geocoder
// (MapLocationFinder needs a Bing Maps key).
func (windowsPlatform) ReverseGeocode(float64, float64) (*model.Address, error) { return nil, nil }

func (windowsPlatform) Geocode(string) (*model.GeocodeResult, error) {
	return nil, model.ErrPlatformUnsupported
}
