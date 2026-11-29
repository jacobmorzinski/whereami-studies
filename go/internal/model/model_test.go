package model

import (
	"errors"
	"fmt"
	"testing"
)

func TestJSONKey(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{ErrPermissionDenied, "permission_denied"},
		{ErrLocationUnavailable, "location_unavailable"},
		{ErrTimeout, "timeout"},
		{ErrPlatformUnsupported, "platform_unsupported"},
		{fmt.Errorf("x: %w", ErrTimeout), "timeout"},
		{errors.New("boom"), "unknown_error"},
	}
	for _, c := range cases {
		if got := JSONKey(c.err); got != c.want {
			t.Errorf("JSONKey(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}
