//go:build amd64 || arm64

package platform

import (
	"context"
	"errors"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"whereami/internal/model"
)

func TestMapHRESULT(t *testing.T) {
	cases := []struct {
		in   error
		want error
	}{
		{hresultError(-2147024891), model.ErrPermissionDenied},    // 0x80070005
		{hresultError(-2147023436), model.ErrTimeout},             // 0x800705B4
		{hresultError(-2147467259), model.ErrLocationUnavailable}, // 0x80004005
		{model.ErrTimeout, model.ErrTimeout},
	}
	for _, c := range cases {
		if got := mapHRESULT(c.in); !errors.Is(got, c.want) {
			t.Errorf("mapHRESULT(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestCheck(t *testing.T) {
	if check(0) != nil || check(1) != nil {
		t.Error("S_OK and S_FALSE must be success")
	}
	var he hresultError
	if err := check(-2147024891); !errors.As(err, &he) || he != hresultError(-2147024891) {
		t.Errorf("check(E_ACCESSDENIED) = %v", err)
	}
	if got := hresultError(-2147024891).Error(); got != "HRESULT 0x80070005" {
		t.Errorf("Error() = %q", got)
	}
}

// fakeAsync is a COM object built in Go: its first field is the vtable
// pointer, like a real one, so a *fakeAsync can be passed where a *comObj is
// expected. Its methods are Go functions turned into C callbacks with
// syscall.NewCallback.
type fakeAsync struct {
	comObj
	statuses  []int32 // returned by get_Status in turn; the last one repeats
	errorCode int32
	canceled  bool
}

var fakeVtbl = func() *[64]uintptr {
	var vt [64]uintptr
	self := func(this *comObj) *fakeAsync { return (*fakeAsync)(unsafe.Pointer(this)) }
	vt[0] = syscall.NewCallback(func(this *comObj, _ uintptr, out **comObj) uintptr { // QueryInterface
		*out = this
		return 0
	})
	refcount := syscall.NewCallback(func(*comObj) uintptr { return 1 })
	vt[1], vt[2] = refcount, refcount // AddRef, Release

	vt[7] = syscall.NewCallback(func(this *comObj, out *int32) uintptr { // get_Status
		f := self(this)
		*out = f.statuses[0]
		if len(f.statuses) > 1 {
			f.statuses = f.statuses[1:]
		}
		return 0
	})
	vt[8] = syscall.NewCallback(func(this *comObj, out *int32) uintptr { // get_ErrorCode
		*out = self(this).errorCode
		return 0
	})
	vt[9] = syscall.NewCallback(func(this *comObj) uintptr { // Cancel
		self(this).canceled = true
		return 0
	})
	return &vt
}()

func newFake(statuses ...int32) *fakeAsync {
	return &fakeAsync{comObj: comObj{vtbl: fakeVtbl}, statuses: statuses}
}

func TestAwaitAsyncCompleted(t *testing.T) {
	f := newFake(asyncStarted, asyncStarted, asyncCompleted)
	if err := awaitAsync(context.Background(), &f.comObj); err != nil {
		t.Errorf("got %v", err)
	}
}

func TestAwaitAsyncErrorCodeMapped(t *testing.T) {
	f := newFake(asyncStarted, asyncError)
	f.errorCode = -2147023436 // HRESULT_FROM_WIN32(ERROR_TIMEOUT)
	err := awaitAsync(context.Background(), &f.comObj)
	if !errors.Is(mapHRESULT(err), model.ErrTimeout) {
		t.Errorf("got %v", err)
	}
}

func TestAwaitAsyncCanceled(t *testing.T) {
	f := newFake(asyncCanceled)
	if err := awaitAsync(context.Background(), &f.comObj); !errors.Is(err, model.ErrTimeout) {
		t.Errorf("got %v", err)
	}
}

func TestAwaitAsyncDeadline(t *testing.T) {
	f := newFake(asyncStarted)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	if err := awaitAsync(ctx, &f.comObj); !errors.Is(err, model.ErrTimeout) {
		t.Errorf("got %v", err)
	}
	if !f.canceled {
		t.Error("Cancel was not called")
	}
}

// Access revoked while the request is running: the operation fails and the
// real HRESULT (E_ACCESSDENIED) is in IAsyncInfo.ErrorCode.
func TestAwaitAsyncAccessDeniedMapped(t *testing.T) {
	f := newFake(asyncStarted, asyncError)
	f.errorCode = -2147024891 // E_ACCESSDENIED
	err := awaitAsync(context.Background(), &f.comObj)
	if !errors.Is(mapHRESULT(err), model.ErrPermissionDenied) {
		t.Errorf("got %v", err)
	}
}
