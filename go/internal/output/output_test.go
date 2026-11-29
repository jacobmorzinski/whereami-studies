package output

import (
	"encoding/json"
	"strings"
	"testing"

	"whereami/internal/model"
)

func TestHumanWithAccuracy(t *testing.T) {
	got := Human(model.Location{Latitude: 40.7128, Longitude: -74.0060}, nil, true)
	want := "Location: 40.7128, -74.0060\nAccuracy: 0m\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHumanAddressSkipsEmpty(t *testing.T) {
	loc := model.Location{Latitude: 38.8977, Longitude: -77.0366, Accuracy: 5}
	addr := &model.Address{Street: "1600 Pennsylvania Ave NW", City: "Washington", PostalCode: "20500", Country: "US"}
	got := Human(loc, addr, false)
	want := "Location: 38.8977, -77.0366\nAddress: 1600 Pennsylvania Ave NW, Washington, 20500, US\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestJSONNullAddress(t *testing.T) {
	out := JSON(model.Location{Latitude: 40.7128, Longitude: -74.006}, nil)
	if !strings.HasSuffix(out, "\n") || strings.Count(out, "\n") != 1 {
		t.Fatalf("want exactly one trailing newline, got %q", out)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatal(err)
	}
	if v["latitude"] != 40.7128 || v["longitude"] != -74.006 || v["accuracy"] != 0.0 {
		t.Errorf("bad numbers: %v", v)
	}
	addr, present := v["address"]
	if !present || addr != nil {
		t.Errorf("address = %v (present %v), want null", addr, present)
	}
}

func TestJSONEscapesAddress(t *testing.T) {
	street := `5 "Q" & <Co> St\ é`
	out := JSON(model.Location{Latitude: 1, Longitude: 2, Accuracy: 3}, &model.Address{Street: street})
	var v struct {
		Address model.Address `json:"address"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatal(err)
	}
	if v.Address.Street != street {
		t.Errorf("round trip: got %q", v.Address.Street)
	}
	if !strings.Contains(out, "&") || !strings.Contains(out, "é") || strings.Contains(out, "\\u0026") {
		t.Errorf("unexpected escaping: %s", out)
	}
}

func TestJSONError(t *testing.T) {
	if got := JSONError("timeout"); got != "{\"error\":\"timeout\"}\n" {
		t.Errorf("got %q", got)
	}
}
