package cli

import (
	"errors"
	"strings"
	"testing"
)

func TestParseCoord(t *testing.T) {
	cases := []struct {
		in       string
		lat, lon float64
	}{
		{" 51.5 , -0.1276", 51.5, -0.1276},
		{"-33.8688,151.2093", -33.8688, 151.2093},
		{"1e1,-2.5E-1", 10, -0.25},
	}
	for _, c := range cases {
		lat, lon, err := ParseCoord(c.in)
		if err != nil || lat != c.lat || lon != c.lon {
			t.Errorf("ParseCoord(%q) = %v, %v, %v; want %v, %v", c.in, lat, lon, err, c.lat, c.lon)
		}
	}
}

func TestParseCoordRejects(t *testing.T) {
	for _, s := range []string{
		"40.7", "abc,def", "1,2,3", "nan,0", "0,inf", "0,-Infinity",
		"+Inf,0", "NaN,1", "0x1p4,0", "1,-0X10", "1_0,2", "1e999,0",
	} {
		if _, _, err := ParseCoord(s); err == nil {
			t.Errorf("ParseCoord(%q) accepted", s)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	cases := [][]string{
		{"--at=91,0"},
		{"--at=0,-180.5"},
		{"--at=1,2", "--mock=1,2"},
		{"--mock=1,2", "Paris"},
		{"   "},
		{"--bogus"},
		{"completions", "bash"},
		{"--json", "--mock=x"},
		{"-x"},
	}
	for _, args := range cases {
		_, err := Parse(args)
		var ue *UsageError
		if !errors.As(err, &ue) {
			t.Errorf("Parse(%q): err = %v, want *UsageError", args, err)
		}
	}
	_, err := Parse([]string{"completions", "bash"})
	if err == nil || !strings.Contains(err.Error(), "completions are not available in this port") {
		t.Errorf("completions message: %v", err)
	}
}

func mustParse(t *testing.T, args ...string) Request {
	t.Helper()
	req, err := Parse(args)
	if err != nil {
		t.Fatalf("Parse(%q): %v", args, err)
	}
	return req
}

func TestMockHyphenValue(t *testing.T) {
	r := mustParse(t, "--mock=-33.8,151.2")
	if r.Mode != ModeMock || r.Coords.Latitude != -33.8 || r.Coords.Longitude != 151.2 {
		t.Errorf("got %+v", r)
	}
}

func TestAtBoundary(t *testing.T) {
	if r := mustParse(t, "--at=90,-180"); r.Mode != ModeAt {
		t.Errorf("got %+v", r)
	}
}

func TestAddressJoined(t *testing.T) {
	if r := mustParse(t, "350", "5th", "Ave"); r.Mode != ModeAddress || r.Address != "350 5th Ave" {
		t.Errorf("got %+v", r)
	}
}

func TestAddressAtSign(t *testing.T) {
	if r := mustParse(t, "@home"); r.Mode != ModeAddress || r.Address != "@home" {
		t.Errorf("got %+v", r)
	}
}

func TestFlagAfterAddress(t *testing.T) {
	if r := mustParse(t, "Paris", "--json"); r.Mode != ModeAddress || r.Address != "Paris" || !r.JSON {
		t.Errorf("got %+v", r)
	}
}

func TestJSONFirst(t *testing.T) {
	if r := mustParse(t, "--json", "--mock=1,2"); r.Mode != ModeMock || !r.JSON {
		t.Errorf("got %+v", r)
	}
}

func TestHelpAndVersion(t *testing.T) {
	for _, a := range []string{"--help", "-h"} {
		if r := mustParse(t, a); r.Mode != ModeHelp {
			t.Errorf("%s: got %+v", a, r)
		}
	}
	for _, a := range []string{"--version", "-v"} {
		if r := mustParse(t, a); r.Mode != ModeVersion {
			t.Errorf("%s: got %+v", a, r)
		}
	}
	if u := Usage(); !strings.Contains(u, "--mock") {
		t.Errorf("Usage() = %q", u)
	}
}

func TestNoArgs(t *testing.T) {
	if r := mustParse(t); r.Mode != ModeCurrent {
		t.Errorf("got %+v", r)
	}
}
