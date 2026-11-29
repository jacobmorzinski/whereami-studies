package platform

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"whereami/internal/model"
)

func TestBoundedReturnsResult(t *testing.T) {
	want := model.Location{Latitude: 1, Longitude: 2, Accuracy: 3}
	got, err := Bounded(context.Background(), func() (model.Location, error) { return want, nil })
	if err != nil || got != want {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestBoundedPassesError(t *testing.T) {
	_, err := Bounded(context.Background(), func() (model.Location, error) {
		return model.Location{}, model.ErrPermissionDenied
	})
	if !errors.Is(err, model.ErrPermissionDenied) {
		t.Errorf("got %v", err)
	}
}

func TestBoundedTimesOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	never := make(chan struct{})
	start := time.Now()
	_, err := Bounded(ctx, func() (model.Location, error) {
		<-never
		return model.Location{}, nil
	})
	if !errors.Is(err, model.ErrTimeout) {
		t.Errorf("got %v, want ErrTimeout", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v", d)
	}
}

// TestNativeUnsupportedOn32BitWindows: the hand-written COM calls pass
// 64-bit values in one register, which only holds on amd64 and arm64, so
// other Windows architectures get the unsupported stand-in.
func TestNativeUnsupportedOn32BitWindows(t *testing.T) {
	if runtime.GOOS != "windows" || runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		t.Skip("only meaningful on 32-bit Windows")
	}
	if _, ok := Native().(unsupported); !ok {
		t.Errorf("Native() = %T, want the unsupported stand-in", Native())
	}
}
