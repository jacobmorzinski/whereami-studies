// Package app is what whereami does, given a parsed request and an OS
// backend. It returns the text and exit code instead of printing, so it can
// be tested with a fake Platform.
package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"whereami/internal/cli"
	"whereami/internal/model"
	"whereami/internal/output"
	"whereami/internal/platform"
)

// Timeout bounds the whole location request.
const Timeout = 10 * time.Second

// Outcome is what main prints, and the exit code.
type Outcome struct {
	Stdout, Stderr string
	Code           int
}

func success(req cli.Request, loc model.Location, addr *model.Address, showAccuracy bool) Outcome {
	if req.JSON {
		return Outcome{Stdout: output.JSON(loc, addr)}
	}
	return Outcome{Stdout: output.Human(loc, addr, showAccuracy)}
}

func failure(req cli.Request, key, message string) Outcome {
	o := Outcome{Stderr: message, Code: 1}
	if req.JSON {
		o.Stdout = output.JSONError(key)
	}
	return o
}

func locationErrorMessage(err error) string {
	switch {
	case errors.Is(err, model.ErrPermissionDenied):
		return "Error: location permission denied.\n" +
			"Grant location access in your system's privacy/location settings.\n"
	case errors.Is(err, model.ErrLocationUnavailable):
		return "Error: location unavailable.\nMake sure location services are enabled.\n"
	case errors.Is(err, model.ErrTimeout):
		return "Error: location request timed out.\n"
	case errors.Is(err, model.ErrPlatformUnsupported):
		return "Error: location is not supported on this platform yet.\n"
	default:
		return fmt.Sprintf("Error: unexpected error (%v)\n", err)
	}
}

// Run carries out req (ModeCurrent, ModeMock, ModeAt or ModeAddress; help
// and version are main's) against p.
func Run(req cli.Request, p platform.Platform, timeout time.Duration) Outcome {
	var loc model.Location
	switch req.Mode {
	case cli.ModeAddress:
		return lookupAddress(req, p)
	case cli.ModeMock:
		return success(req, req.Coords, nil, true)
	case cli.ModeAt:
		loc = req.Coords
	default:
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		var err error
		if loc, err = p.GetLocation(ctx); err != nil {
			return failure(req, model.JSONKey(err), locationErrorMessage(err))
		}
	}

	// A geocoder failure here just means no address.
	addr, err := p.ReverseGeocode(loc.Latitude, loc.Longitude)
	if err != nil {
		addr = nil
	}
	isAt := req.Mode == cli.ModeAt
	o := success(req, loc, addr, !isAt)
	// With --at the address is the whole point, so say so when there isn't one.
	if isAt && addr == nil {
		o.Stderr = "Warning: no address found for these coordinates.\n"
	}
	return o
}

func lookupAddress(req cli.Request, p platform.Platform) Outcome {
	found, err := p.Geocode(req.Address)
	switch {
	case errors.Is(err, model.ErrPlatformUnsupported):
		return failure(req, "platform_unsupported", "Error: address lookup is not supported on this platform.\n")
	case err != nil:
		return failure(req, model.JSONKey(err), locationErrorMessage(err))
	case found == nil:
		return failure(req, "address_not_found", fmt.Sprintf(
			"Error: couldn't find a location for \"%s\".\nCheck the address and your network connection.\n", req.Address))
	}
	return success(req, found.Location, &found.Address, false)
}
