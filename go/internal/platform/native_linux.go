// Linux backend: GeoClue2 over the system D-Bus, with godbus/dbus. It has
// the same conversation as rust/src/platform/linux.rs and
// original/whereami/src/platform/linux.zig: create a client, say who we are
// and how accurate we want to be, listen for LocationUpdated, start, read
// the fix, stop.
//
// The _linux suffix in the file name is the build constraint: this file is
// compiled only when GOOS=linux, so godbus is never built for other OSes.
//
// Unlike the Windows backend, this one doesn't need Bounded: godbus takes a
// context.Context on every call and delivers signals on a Go channel, so
// the request's deadline reaches every step directly. Only connecting takes
// no context (see connect).

package platform

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"

	"whereami/internal/model"
)

const osName = "linux"

const propertiesIface = "org.freedesktop.DBus.Properties"

type linuxPlatform struct{}

func native() Platform { return linuxPlatform{} }

func (linuxPlatform) GetLocation(ctx context.Context) (model.Location, error) {
	loc, err := query(ctx)
	return loc, queryErr(ctx, err)
}

// connect opens a private system-bus connection (dbus.SystemBus() would be a
// process-wide shared one). Connecting takes no context, so it runs in a
// goroutine and we stop waiting when ctx is done; a connection that arrives
// after that is closed. (dbus.WithContext would bound it too, but it closes
// the connection the moment ctx ends, so Stop could never be sent.)
func connect(ctx context.Context) (*dbus.Conn, error) {
	type result struct {
		conn *dbus.Conn
		err  error
	}
	done := make(chan result, 1)
	go func() {
		conn, err := dbus.ConnectSystemBus()
		done <- result{conn, err}
	}()
	select {
	case r := <-done:
		return r.conn, r.err
	case <-ctx.Done():
		go func() {
			if r := <-done; r.conn != nil {
				r.conn.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func query(ctx context.Context) (model.Location, error) {
	conn, err := connect(ctx)
	if err != nil {
		return model.Location{}, err
	}
	defer conn.Close()

	var client dbus.ObjectPath
	manager := conn.Object(geoclueService, managerPath)
	if err := manager.CallWithContext(ctx, managerIface+".CreateClient", 0).Store(&client); err != nil {
		return model.Location{}, err
	}
	obj := conn.Object(geoclueService, client)
	set := func(name string, value any) error {
		return obj.CallWithContext(ctx, propertiesIface+".Set", 0, clientIface, name, dbus.MakeVariant(value)).Err
	}
	if err := set("DesktopId", desktopID); err != nil {
		return model.Location{}, err
	}
	if err := set("RequestedAccuracyLevel", accuracyExact); err != nil {
		return model.Location{}, err
	}

	// Subscribe before Start, or the first update could arrive unheard.
	if err := conn.AddMatchSignalContext(ctx,
		dbus.WithMatchObjectPath(client),
		dbus.WithMatchInterface(clientIface),
		dbus.WithMatchMember("LocationUpdated"),
	); err != nil {
		return model.Location{}, err
	}
	sigs := make(chan *dbus.Signal, 16)
	conn.Signal(sigs)

	if err := obj.CallWithContext(ctx, clientIface+".Start", 0).Err; err != nil {
		return model.Location{}, err
	}
	defer func() {
		// Best effort, with its own short limit: ctx may already be over.
		stopCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = obj.CallWithContext(stopCtx, clientIface+".Stop", 0).Err
	}()

	// Turn our LocationUpdated signals into fixes. done ends the goroutine
	// when we return (it runs before conn.Close, deferred earlier).
	done := make(chan struct{})
	defer close(done)
	fixes := make(chan model.Location)
	go func() {
		for {
			select {
			case <-done:
				return
			case sig, ok := <-sigs:
				if !ok {
					return
				}
				path, ours := locationPath(sig, client)
				if !ours {
					continue
				}
				loc, err := readLocation(ctx, conn.Object(geoclueService, path))
				if err != nil {
					continue // skip an update we can't read
				}
				select {
				case fixes <- loc:
				case <-done:
					return
				}
			}
		}
	}()

	return bestFix(ctx, fixes, bestFixWindow)
}

// readLocation reads one org.freedesktop.GeoClue2.Location object.
func readLocation(ctx context.Context, obj dbus.BusObject) (model.Location, error) {
	get := func(name string) (float64, error) {
		var v dbus.Variant
		if err := obj.CallWithContext(ctx, propertiesIface+".Get", 0, locationIface, name).Store(&v); err != nil {
			return 0, err
		}
		f, ok := v.Value().(float64)
		if !ok {
			return 0, model.ErrLocationUnavailable
		}
		return f, nil
	}
	var loc model.Location
	var err error
	if loc.Latitude, err = get("Latitude"); err != nil {
		return loc, err
	}
	if loc.Longitude, err = get("Longitude"); err != nil {
		return loc, err
	}
	loc.Accuracy, err = get("Accuracy")
	return loc, err
}

// ReverseGeocode finds no address: GeoClue has no geocoder.
func (linuxPlatform) ReverseGeocode(float64, float64) (*model.Address, error) { return nil, nil }

func (linuxPlatform) Geocode(string) (*model.GeocodeResult, error) {
	return nil, model.ErrPlatformUnsupported
}
