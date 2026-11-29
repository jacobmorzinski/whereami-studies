package platform

import (
	"context"
	"errors"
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
