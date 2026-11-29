package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"whereami/internal/cli"
	"whereami/internal/model"
)

// fake is a Platform whose answers the test sets.
type fake struct {
	loc    model.Location
	locErr error
	addr   *model.Address
	geo    *model.GeocodeResult
	geoErr error
}

func (f fake) GetLocation(context.Context) (model.Location, error) { return f.loc, f.locErr }
func (f fake) ReverseGeocode(float64, float64) (*model.Address, error) {
	return f.addr, nil
}
func (f fake) Geocode(string) (*model.GeocodeResult, error) { return f.geo, f.geoErr }

func seattle() fake {
	return fake{loc: model.Location{Latitude: 47.6062, Longitude: -122.3321, Accuracy: 12.4}}
}

func hoyt() *model.Address {
	return &model.Address{Street: "45 Hoyt St", City: "New York", State: "NY", PostalCode: "11201", Country: "US"}
}

func run(req cli.Request, f fake) Outcome { return Run(req, f, time.Second) }

func at(lat, lon float64) model.Location { return model.Location{Latitude: lat, Longitude: lon} }

func TestCurrentOKHuman(t *testing.T) {
	o := run(cli.Request{Mode: cli.ModeCurrent}, seattle())
	if o.Stdout != "Location: 47.6062, -122.3321\nAccuracy: 12m\n" || o.Code != 0 {
		t.Errorf("%+v", o)
	}
}

func TestCurrentPermissionDeniedJSON(t *testing.T) {
	f := seattle()
	f.locErr = model.ErrPermissionDenied
	o := run(cli.Request{Mode: cli.ModeCurrent, JSON: true}, f)
	if o.Stdout != "{\"error\":\"permission_denied\"}\n" || o.Code != 1 ||
		!strings.HasPrefix(o.Stderr, "Error: location permission denied.") {
		t.Errorf("%+v", o)
	}
}

func TestCurrentTimeoutHuman(t *testing.T) {
	f := seattle()
	f.locErr = model.ErrTimeout
	o := run(cli.Request{Mode: cli.ModeCurrent}, f)
	if o.Stdout != "" || o.Stderr != "Error: location request timed out.\n" || o.Code != 1 {
		t.Errorf("%+v", o)
	}
}

func TestCurrentUnsupported(t *testing.T) {
	f := seattle()
	f.locErr = model.ErrPlatformUnsupported
	o := run(cli.Request{Mode: cli.ModeCurrent}, f)
	if o.Stderr != "Error: location is not supported on this platform yet.\n" || o.Code != 1 {
		t.Errorf("%+v", o)
	}
}

func TestMockSkipsReverseGeocode(t *testing.T) {
	f := seattle()
	f.addr = hoyt()
	o := run(cli.Request{Mode: cli.ModeMock, Coords: at(1, 2)}, f)
	if strings.Contains(o.Stdout, "Address:") || o.Code != 0 {
		t.Errorf("%+v", o)
	}
}

func TestAtNoAddressWarns(t *testing.T) {
	o := run(cli.Request{Mode: cli.ModeAt, Coords: at(1, 2)}, seattle())
	if o.Stdout != "Location: 1.0000, 2.0000\n" ||
		o.Stderr != "Warning: no address found for these coordinates.\n" || o.Code != 0 {
		t.Errorf("%+v", o)
	}
}

func TestAddressNotFoundJSON(t *testing.T) {
	o := run(cli.Request{Mode: cli.ModeAddress, Address: "Nowhere", JSON: true}, seattle())
	if o.Stdout != "{\"error\":\"address_not_found\"}\n" || o.Code != 1 ||
		!strings.Contains(o.Stderr, "couldn't find a location for \"Nowhere\"") {
		t.Errorf("%+v", o)
	}
}

func TestAddressFoundNoAccuracy(t *testing.T) {
	f := seattle()
	f.geo = &model.GeocodeResult{Location: at(40.6892, -73.9857), Address: *hoyt()}
	o := run(cli.Request{Mode: cli.ModeAddress, Address: "45 Hoyt St"}, f)
	if !strings.Contains(o.Stdout, "Address: 45 Hoyt St, New York, NY, 11201, US\n") ||
		strings.Contains(o.Stdout, "Accuracy:") || o.Code != 0 {
		t.Errorf("%+v", o)
	}
}

func TestAddressUnsupported(t *testing.T) {
	f := seattle()
	f.geoErr = model.ErrPlatformUnsupported
	o := run(cli.Request{Mode: cli.ModeAddress, Address: "Paris"}, f)
	if o.Stderr != "Error: address lookup is not supported on this platform.\n" || o.Code != 1 || o.Stdout != "" {
		t.Errorf("%+v", o)
	}
	o = run(cli.Request{Mode: cli.ModeAddress, Address: "Paris", JSON: true}, f)
	if o.Stdout != "{\"error\":\"platform_unsupported\"}\n" {
		t.Errorf("%+v", o)
	}
}

func TestUnknownError(t *testing.T) {
	f := seattle()
	f.locErr = errors.New("boom")
	o := run(cli.Request{Mode: cli.ModeCurrent, JSON: true}, f)
	if o.Stderr != "Error: unexpected error (boom)\n" || o.Stdout != "{\"error\":\"unknown_error\"}\n" || o.Code != 1 {
		t.Errorf("%+v", o)
	}
}
