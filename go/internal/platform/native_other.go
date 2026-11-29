//go:build !windows || !(amd64 || arm64)

// The stand-in for every OS without a backend yet, and for 32-bit Windows
// (the hand-written COM calls in native_windows.go pass 64-bit values in one
// register, which only holds on amd64 and arm64). When Linux or macOS gets a
// backend, add native_linux.go / native_darwin.go and exclude that OS here
// (for example //go:build !linux && (!windows || !(amd64 || arm64))).

package platform

import "runtime"

var osName = func() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}()

func native() Platform { return unsupported{} }
