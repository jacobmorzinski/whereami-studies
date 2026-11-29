// Package cli parses the command line: pflag does the grammar, and Parse
// adds whereami's own rules on top.
package cli

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/spf13/pflag"

	"whereami/internal/model"
)

// Mode is what the user asked for.
type Mode int

const (
	ModeCurrent Mode = iota // ask the OS where we are
	ModeMock                // pretend we're at Coords; no lookups at all
	ModeAt                  // reverse-geocode Coords
	ModeAddress             // forward-geocode Address
	ModeHelp                // print Usage()
	ModeVersion             // print the version line
)

// Request is a parsed command line.
type Request struct {
	Mode    Mode
	JSON    bool
	Coords  model.Location // for ModeMock and ModeAt; Accuracy is 0
	Address string         // for ModeAddress
}

// UsageError is a command-line mistake: the caller prints it and exits 2.
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

func usageErr(format string, args ...any) error {
	return &UsageError{fmt.Sprintf(format, args...)}
}

// flags holds the values pflag fills in.
type flags struct {
	json, version, help bool
	mock, at            string
}

func newFlagSet(f *flags) *pflag.FlagSet {
	fs := pflag.NewFlagSet("whereami", pflag.ContinueOnError)
	fs.SetOutput(io.Discard) // errors come back to us; main decides what to print
	fs.SortFlags = false
	fs.BoolVar(&f.json, "json", false, "output as JSON")
	fs.StringVar(&f.mock, "mock", "", "use coordinates `LAT,LON` instead of location services")
	fs.StringVar(&f.at, "at", "", "look up the address at `LAT,LON` (macOS)")
	fs.BoolVarP(&f.version, "version", "v", false, "show version")
	// Defined explicitly so pflag treats it as an ordinary flag rather than
	// returning pflag.ErrHelp.
	fs.BoolVarP(&f.help, "help", "h", false, "show this help")
	return fs
}

// Parse parses args (without the program name). Every mistake comes back as
// a *UsageError.
func Parse(args []string) (Request, error) {
	var f flags
	fs := newFlagSet(&f)
	if err := fs.Parse(args); err != nil {
		return Request{}, &UsageError{err.Error()}
	}
	req := Request{JSON: f.json}
	switch {
	case f.help:
		req.Mode = ModeHelp
		return req, nil
	case f.version:
		req.Mode = ModeVersion
		return req, nil
	}

	words := fs.Args()
	if len(words) > 0 && words[0] == "completions" {
		return Request{}, usageErr("completions are not available in this port")
	}
	hasMock, hasAt := fs.Changed("mock"), fs.Changed("at")
	var mock, at model.Location
	var err error
	if hasMock {
		if mock, err = coords("--mock", f.mock); err != nil {
			return Request{}, err
		}
	}
	if hasAt {
		if at, err = coords("--at", f.at); err != nil {
			return Request{}, err
		}
		if at.Latitude < -90 || at.Latitude > 90 || at.Longitude < -180 || at.Longitude > 180 {
			return Request{}, usageErr("--at coordinates out of range (latitude -90..90, longitude -180..180)")
		}
	}
	hasAddress := len(words) > 0
	address := strings.TrimSpace(strings.Join(words, " "))
	switch {
	case hasAddress && address == "":
		return Request{}, usageErr("address is empty")
	case hasAddress && (hasAt || hasMock):
		return Request{}, usageErr("an address can't be combined with --at or --mock")
	case hasAt && hasMock:
		return Request{}, usageErr("--at and --mock can't be used together")
	}

	switch {
	case hasMock:
		req.Mode, req.Coords = ModeMock, mock
	case hasAt:
		req.Mode, req.Coords = ModeAt, at
	case hasAddress:
		req.Mode, req.Address = ModeAddress, address
	default:
		req.Mode = ModeCurrent
	}
	return req, nil
}

func coords(flag, value string) (model.Location, error) {
	lat, lon, err := ParseCoord(value)
	if err != nil {
		return model.Location{}, usageErr("invalid %s value %q: %v", flag, value, err)
	}
	return model.Location{Latitude: lat, Longitude: lon}, nil
}

// ParseCoord parses "LAT,LON": split at the first comma, trim spaces, and
// require two finite decimal numbers. strconv.ParseFloat is already
// locale-independent, but it also accepts inf, nan, hex floats and (with a
// base prefix) underscores, which whereami does not.
func ParseCoord(s string) (lat, lon float64, err error) {
	a, b, ok := strings.Cut(s, ",")
	if !ok {
		return 0, 0, errors.New("expected LAT,LON (e.g. 40.7128,-74.0060)")
	}
	if lat, err = decimal(a); err != nil {
		return 0, 0, err
	}
	if lon, err = decimal(b); err != nil {
		return 0, 0, err
	}
	return lat, lon, nil
}

func decimal(part string) (float64, error) {
	part = strings.Trim(part, " ")
	unsigned := strings.TrimLeft(part, "+-")
	if strings.HasPrefix(unsigned, "0x") || strings.HasPrefix(unsigned, "0X") || strings.Contains(part, "_") {
		return 0, fmt.Errorf("%q is not a decimal number", part)
	}
	v, err := strconv.ParseFloat(part, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%q is not a finite number", part)
	}
	return v, nil
}

// Usage is the --help text.
func Usage() string {
	var b strings.Builder
	b.WriteString("Get your current location using native OS location services,\n")
	b.WriteString("or look up an address or a pair of coordinates.\n\n")
	b.WriteString("Usage: whereami [flags] [ADDRESS...]\n\nFlags:\n")
	b.WriteString(newFlagSet(&flags{}).FlagUsages())
	b.WriteString("\nExamples:\n")
	b.WriteString("  whereami\n")
	b.WriteString("  whereami --at=40.6892,-73.9857\n")
	b.WriteString("  whereami \"1600 Pennsylvania Ave NW, Washington, DC\" --json\n\n")
	b.WriteString("Go port of whereami by George Mandis: https://github.com/georgemandis/whereami\n")
	return b.String()
}
