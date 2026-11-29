// Package model holds the data whereami works with, independent of OS and
// output format.
package model

import "errors"

// Location is a position fix. Accuracy is in meters; 0 for coordinates the
// user gave us.
type Location struct {
	Latitude  float64
	Longitude float64
	Accuracy  float64
}

// Address is a postal address. Fields the geocoder didn't supply are empty.
type Address struct {
	Street     string `json:"street"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

// GeocodeResult is a forward-geocoded address: where it is, plus its
// normalized components.
type GeocodeResult struct {
	Location Location
	Address  Address
}

// The error kinds a platform reports. Callers match them with errors.Is, so
// a backend may wrap them with more detail.
var (
	ErrPermissionDenied    = errors.New("permission denied")
	ErrLocationUnavailable = errors.New("location unavailable")
	ErrTimeout             = errors.New("timeout")
	ErrPlatformUnsupported = errors.New("platform unsupported")
)

// JSONKey is the value of "error" in --json output for err.
func JSONKey(err error) string {
	switch {
	case errors.Is(err, ErrPermissionDenied):
		return "permission_denied"
	case errors.Is(err, ErrLocationUnavailable):
		return "location_unavailable"
	case errors.Is(err, ErrTimeout):
		return "timeout"
	case errors.Is(err, ErrPlatformUnsupported):
		return "platform_unsupported"
	default:
		return "unknown_error"
	}
}
