package platform

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"whereami/internal/model"
)

func TestMapErrName(t *testing.T) {
	cases := []struct {
		name string
		want error
	}{
		{"org.freedesktop.DBus.Error.AccessDenied", model.ErrPermissionDenied},
		{"org.freedesktop.DBus.Error.ServiceUnknown", model.ErrLocationUnavailable},
		{"org.freedesktop.DBus.Error.Failed", model.ErrLocationUnavailable},
		{"", model.ErrLocationUnavailable},
	}
	for _, c := range cases {
		if got := mapErrName(c.name); !errors.Is(got, c.want) {
			t.Errorf("mapErrName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMapErrDBusError(t *testing.T) {
	denied := dbus.Error{Name: "org.freedesktop.DBus.Error.AccessDenied"}
	if got := mapErr(denied); !errors.Is(got, model.ErrPermissionDenied) {
		t.Errorf("value: got %v", got)
	}
	if got := mapErr(&denied); !errors.Is(got, model.ErrPermissionDenied) {
		t.Errorf("pointer: got %v", got)
	}
	unknown := dbus.Error{Name: "org.freedesktop.DBus.Error.ServiceUnknown"}
	if got := mapErr(unknown); !errors.Is(got, model.ErrLocationUnavailable) {
		t.Errorf("ServiceUnknown: got %v", got)
	}
}

func TestMapErrContextIsTimeout(t *testing.T) {
	for _, err := range []error{fmt.Errorf("call: %w", context.DeadlineExceeded), context.Canceled} {
		if got := mapErr(err); !errors.Is(got, model.ErrTimeout) {
			t.Errorf("mapErr(%v) = %v, want ErrTimeout", err, got)
		}
	}
}

func TestMapErrOther(t *testing.T) {
	if got := mapErr(errors.New("dial unix /x: connect: no such file")); !errors.Is(got, model.ErrLocationUnavailable) {
		t.Errorf("got %v", got)
	}
	if got := mapErr(nil); got != nil {
		t.Errorf("mapErr(nil) = %v", got)
	}
}

func TestLocationPath(t *testing.T) {
	client := dbus.ObjectPath("/org/freedesktop/GeoClue2/Client/1")
	sig := func(path dbus.ObjectPath, name string, body ...any) *dbus.Signal {
		return &dbus.Signal{Path: path, Name: name, Body: body}
	}
	updated := clientIface + ".LocationUpdated"
	if p, ok := locationPath(sig(client, updated, dbus.ObjectPath("/"), dbus.ObjectPath("/L/2")), client); !ok || p != "/L/2" {
		t.Errorf("ours: got %q, %v", p, ok)
	}
	rejects := map[string]*dbus.Signal{
		"other client": sig("/org/freedesktop/GeoClue2/Client/9", updated, dbus.ObjectPath("/"), dbus.ObjectPath("/L/2")),
		"NameAcquired": sig(client, "org.freedesktop.DBus.NameAcquired", dbus.ObjectPath("/"), dbus.ObjectPath("/L/2")),
		"short body":   sig(client, updated, dbus.ObjectPath("/")),
		"string arg":   sig(client, updated, dbus.ObjectPath("/"), "/L/2"),
	}
	for name, s := range rejects {
		if _, ok := locationPath(s, client); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func fix(a float64) model.Location { return model.Location{Latitude: 1, Longitude: 2, Accuracy: a} }

func ctxFor(t *testing.T, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}

func TestBestFixPrefersFineAfterCoarse(t *testing.T) {
	ch := make(chan model.Location, 2)
	ch <- fix(25000)
	ch <- fix(10)
	got, err := bestFix(ctxFor(t, 5*time.Second), ch, 20*time.Millisecond)
	if err != nil || got != fix(10) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestBestFixTieKeepsFirst(t *testing.T) {
	ch := make(chan model.Location, 2)
	ch <- model.Location{Latitude: 1, Longitude: 1, Accuracy: 10}
	ch <- model.Location{Latitude: 2, Longitude: 2, Accuracy: 10}
	got, err := bestFix(ctxFor(t, 5*time.Second), ch, 20*time.Millisecond)
	if want := (model.Location{Latitude: 1, Longitude: 1, Accuracy: 10}); err != nil || got != want {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestBestFixSingleFixReturnsAfterGrace(t *testing.T) {
	ch := make(chan model.Location, 1)
	ch <- fix(5)
	start := time.Now()
	got, err := bestFix(ctxFor(t, 5*time.Second), ch, 50*time.Millisecond)
	elapsed := time.Since(start)
	if err != nil || got != fix(5) {
		t.Errorf("got %v, %v", got, err)
	}
	if elapsed < 45*time.Millisecond || elapsed >= time.Second {
		t.Errorf("elapsed %v", elapsed)
	}
}

func TestBestFixIgnoresFixAfterWindow(t *testing.T) {
	ch := make(chan model.Location, 2)
	ch <- fix(100)
	go func() {
		time.Sleep(150 * time.Millisecond)
		ch <- fix(1)
	}()
	got, err := bestFix(ctxFor(t, 5*time.Second), ch, 50*time.Millisecond)
	if err != nil || got != fix(100) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestBestFixClampsGraceToDeadline(t *testing.T) {
	ch := make(chan model.Location, 1)
	ch <- fix(5)
	start := time.Now()
	got, err := bestFix(ctxFor(t, 80*time.Millisecond), ch, 250*time.Millisecond)
	if err != nil || got != fix(5) {
		t.Errorf("got %v, %v", got, err)
	}
	if elapsed := time.Since(start); elapsed >= 150*time.Millisecond {
		t.Errorf("waited %v", elapsed)
	}
}

// Cancelled with no deadline: the ctx.Done() way out.
func TestBestFixTimeoutWithoutFix(t *testing.T) {
	ch := make(chan model.Location)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	t.Cleanup(cancel)
	start := time.Now()
	_, err := bestFix(ctx, ch, 250*time.Millisecond)
	elapsed := time.Since(start)
	if !errors.Is(err, model.ErrTimeout) {
		t.Errorf("got %v, want ErrTimeout", err)
	}
	if elapsed < 40*time.Millisecond || elapsed >= 500*time.Millisecond {
		t.Errorf("elapsed %v", elapsed)
	}
}

func TestBestFixClosedWithoutFix(t *testing.T) {
	ch := make(chan model.Location)
	close(ch)
	start := time.Now()
	_, err := bestFix(ctxFor(t, 5*time.Second), ch, 250*time.Millisecond)
	if !errors.Is(err, model.ErrLocationUnavailable) {
		t.Errorf("got %v, want ErrLocationUnavailable", err)
	}
	if elapsed := time.Since(start); elapsed >= 50*time.Millisecond {
		t.Errorf("waited %v", elapsed)
	}
}

func TestMapErrKeepsSentinels(t *testing.T) {
	for _, s := range []error{model.ErrTimeout, model.ErrPermissionDenied, model.ErrLocationUnavailable} {
		if got := mapErr(s); !errors.Is(got, s) {
			t.Errorf("mapErr(%v) = %v", s, got)
		}
	}
}

func TestQueryErrAfterDeadlineIsTimeout(t *testing.T) {
	expired, cancel := context.WithCancel(context.Background())
	cancel()
	closed := errors.New("read unix @->/run/dbus/system_bus_socket: use of closed network connection")
	if got := queryErr(expired, closed); !errors.Is(got, model.ErrTimeout) {
		t.Errorf("expired ctx: got %v, want ErrTimeout", got)
	}
	if got := queryErr(context.Background(), closed); !errors.Is(got, model.ErrLocationUnavailable) {
		t.Errorf("live ctx: got %v, want ErrLocationUnavailable", got)
	}
	denied := dbus.Error{Name: "org.freedesktop.DBus.Error.AccessDenied"}
	if got := queryErr(expired, denied); !errors.Is(got, model.ErrPermissionDenied) {
		t.Errorf("expired ctx, AccessDenied: got %v", got)
	}
	if got := queryErr(expired, nil); got != nil {
		t.Errorf("nil: got %v", got)
	}
}

// With no fix, bestFix gives up deadlineMargin before the deadline, leaving
// time for Stop.
func TestBestFixNoFixLeavesMarginForStop(t *testing.T) {
	ch := make(chan model.Location)
	start := time.Now()
	_, err := bestFix(ctxFor(t, 150*time.Millisecond), ch, 250*time.Millisecond)
	elapsed := time.Since(start)
	if !errors.Is(err, model.ErrTimeout) {
		t.Errorf("got %v, want ErrTimeout", err)
	}
	if elapsed < 90*time.Millisecond || elapsed >= 130*time.Millisecond {
		t.Errorf("elapsed %v, want about 100ms", elapsed)
	}
}
