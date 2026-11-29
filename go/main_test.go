package main

import "testing"

func TestUsageMessage(t *testing.T) {
	got := usageMessage("completions are not available in this port")
	want := "Error: completions are not available in this port\nRun 'whereami --help' for usage.\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
