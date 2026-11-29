// Package output turns results into the text whereami prints.
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"whereami/internal/model"
)

// Human is the human-readable output. showAccuracy is false for looked-up
// places, which have no position fix.
func Human(loc model.Location, addr *model.Address, showAccuracy bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Location: %.4f, %.4f\n", loc.Latitude, loc.Longitude)
	if showAccuracy {
		fmt.Fprintf(&b, "Accuracy: %.0fm\n", loc.Accuracy)
	}
	if addr != nil {
		var parts []string
		for _, f := range []string{addr.Street, addr.City, addr.State, addr.PostalCode, addr.Country} {
			if f != "" {
				parts = append(parts, f)
			}
		}
		fmt.Fprintf(&b, "Address: %s\n", strings.Join(parts, ", "))
	}
	return b.String()
}

type jsonOutput struct {
	Latitude  float64        `json:"latitude"`
	Longitude float64        `json:"longitude"`
	Accuracy  float64        `json:"accuracy"`
	Address   *model.Address `json:"address"` // nil encodes as null
}

// JSON is one line of JSON; "address" is null when addr is nil.
func JSON(loc model.Location, addr *model.Address) string {
	return encode(jsonOutput{loc.Latitude, loc.Longitude, loc.Accuracy, addr})
}

// JSONError is {"error":"<key>"} for runtime errors in --json mode.
func JSONError(key string) string {
	return encode(struct {
		Error string `json:"error"`
	}{key})
}

// encode marshals v on one line with a trailing newline. HTML escaping is
// off so an address like "A & B" prints as written, not "A & B".
func encode(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err) // plain structs of strings and finite floats always encode
	}
	return b.String()
}
