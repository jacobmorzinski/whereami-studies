// Package platform is the OS boundary. Each OS gets one implementation of
// Platform, in a file whose name ends in _<GOOS>.go (or that carries a
// //go:build line); the Go toolchain compiles only the files for the OS it
// is building for, so other OSes' code isn't even built.
package platform

import (
	"context"

	"whereami/internal/model"
)

// Platform is what whereami needs from the OS.
type Platform interface {
	// GetLocation asks the OS for the current position, giving up when ctx
	// is done.
	GetLocation(ctx context.Context) (model.Location, error)
	// ReverseGeocode turns coordinates into an address. nil, nil means no
	// geocoder or no match.
	ReverseGeocode(lat, lon float64) (*model.Address, error)
	// Geocode turns an address into coordinates. nil, nil means no match;
	// model.ErrPlatformUnsupported means this OS has no geocoder.
	Geocode(query string) (*model.GeocodeResult, error)
}

// Native returns this OS's implementation.
func Native() Platform { return native() }

// Version is the --version line, without the newline.
var Version = "whereami 0.4.0 (" + osName + ")"

// Bounded runs a blocking OS query in its own goroutine and gives up when
// ctx is done.
//
// OS calls can block with no limit of their own. If time runs out, Bounded
// returns model.ErrTimeout and leaves the goroutine behind; the process
// exits right after, which ends it. The channel is buffered so that late
// goroutine can still send and finish.
func Bounded(ctx context.Context, query func() (model.Location, error)) (model.Location, error) {
	type result struct {
		loc model.Location
		err error
	}
	done := make(chan result, 1)
	go func() {
		loc, err := query()
		done <- result{loc, err}
	}()
	select {
	case r := <-done:
		return r.loc, r.err
	case <-ctx.Done():
		return model.Location{}, model.ErrTimeout
	}
}
