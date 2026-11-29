package platform

import (
	"context"

	"whereami/internal/model"
)

// unsupported is the Platform for systems without a backend (see
// native_other.go). It is built everywhere, so tests on any OS can use it.
type unsupported struct{}

func (unsupported) GetLocation(context.Context) (model.Location, error) {
	return model.Location{}, model.ErrPlatformUnsupported
}

// ReverseGeocode finds no address, so --at still prints the coordinates.
func (unsupported) ReverseGeocode(float64, float64) (*model.Address, error) { return nil, nil }

func (unsupported) Geocode(string) (*model.GeocodeResult, error) {
	return nil, model.ErrPlatformUnsupported
}
