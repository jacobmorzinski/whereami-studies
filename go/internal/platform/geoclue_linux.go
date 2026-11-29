// The parts of the Linux backend that don't need a bus: GeoClue2's names,
// how D-Bus errors become whereami's, which signals are ours, and which fix
// wins (spec/behavior.md, "Linux fix selection"). native_linux.go has the
// conversation itself.

package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"

	"whereami/internal/model"
)

const (
	geoclueService = "org.freedesktop.GeoClue2"
	managerPath    = dbus.ObjectPath("/org/freedesktop/GeoClue2/Manager")
	managerIface   = "org.freedesktop.GeoClue2.Manager"
	clientIface    = "org.freedesktop.GeoClue2.Client"
	locationIface  = "org.freedesktop.GeoClue2.Location"

	desktopID            = "whereami"
	accuracyExact uint32 = 8 // GClueAccuracyLevel EXACT; D-Bus type "u"

	// After the first fix, keep listening this long for a better one.
	bestFixWindow = 250 * time.Millisecond
	// ...but stop this far short of the deadline, to leave time to answer.
	deadlineMargin = 50 * time.Millisecond
)

// mapErrName maps a D-Bus error name to a whereami error.
func mapErrName(name string) error {
	if strings.Contains(name, "AccessDenied") {
		return model.ErrPermissionDenied
	}
	return model.ErrLocationUnavailable
}

// mapErr turns an error from godbus into one of the model sentinels,
// keeping the original text as detail.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	var sentinel error
	var e dbus.Error
	var ep *dbus.Error
	switch {
	case isSentinel(err):
		return err // already ours (bestFix's ErrTimeout, for one)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		sentinel = model.ErrTimeout
	case errors.As(err, &e):
		sentinel = mapErrName(e.Name)
	case errors.As(err, &ep) && ep != nil:
		sentinel = mapErrName(ep.Name)
	default:
		sentinel = model.ErrLocationUnavailable
	}
	return fmt.Errorf("%w (%v)", sentinel, err)
}

// locationPath reports whether sig is our client's LocationUpdated and, if
// so, returns the new location's object path. godbus sends every signal the
// connection receives to the same channel, so this is the filter.
func locationPath(sig *dbus.Signal, client dbus.ObjectPath) (dbus.ObjectPath, bool) {
	if sig == nil || sig.Path != client || sig.Name != clientIface+".LocationUpdated" || len(sig.Body) != 2 {
		return "", false
	}
	p, ok := sig.Body[1].(dbus.ObjectPath)
	return p, ok
}

// bestFix waits for the first fix, then keeps reading for grace and returns
// the most accurate fix seen; on a tie, the earlier one. Both waits end
// deadlineMargin before ctx's deadline, leaving time to send Stop.
func bestFix(ctx context.Context, fixes <-chan model.Location, grace time.Duration) (model.Location, error) {
	deadline, hasDeadline := ctx.Deadline()
	var giveUp <-chan time.Time // nil (never fires) without a deadline
	if hasDeadline {
		t := time.NewTimer(time.Until(deadline.Add(-deadlineMargin)))
		defer t.Stop()
		giveUp = t.C
	}

	var best model.Location
	select {
	case f, ok := <-fixes:
		if !ok {
			return model.Location{}, model.ErrLocationUnavailable
		}
		best = f
	case <-giveUp:
		return model.Location{}, model.ErrTimeout
	case <-ctx.Done():
		return model.Location{}, model.ErrTimeout
	}

	end := time.Now().Add(grace)
	if hasDeadline && deadline.Add(-deadlineMargin).Before(end) {
		end = deadline.Add(-deadlineMargin)
	}
	window := time.NewTimer(time.Until(end))
	defer window.Stop()
	for {
		select {
		case f, ok := <-fixes:
			if !ok {
				return best, nil
			}
			if f.Accuracy < best.Accuracy {
				best = f
			}
		case <-window.C:
			return best, nil
		case <-ctx.Done():
			return best, nil
		}
	}
}

// queryErr is mapErr for the result of a whole request. Once ctx is over, a
// failure that isn't a D-Bus error reply (a closed connection, a read cut
// short) is the deadline's doing, so it's a timeout.
func queryErr(ctx context.Context, err error) error {
	var e dbus.Error
	var ep *dbus.Error
	if err != nil && ctx.Err() != nil && !errors.As(err, &e) && !errors.As(err, &ep) && !isSentinel(err) {
		return fmt.Errorf("%w (%v)", model.ErrTimeout, err)
	}
	return mapErr(err)
}

// isSentinel reports whether err already is (or wraps) a model error.
func isSentinel(err error) bool {
	for _, s := range []error{model.ErrPermissionDenied, model.ErrLocationUnavailable, model.ErrTimeout, model.ErrPlatformUnsupported} {
		if errors.Is(err, s) {
			return true
		}
	}
	return false
}
