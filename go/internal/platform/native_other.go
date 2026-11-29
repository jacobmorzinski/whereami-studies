//go:build !linux && (!windows || !(amd64 || arm64))

// The stand-in for every OS without a backend yet (macOS, for now), and for
// 32-bit Windows (the hand-written COM calls in native_windows.go pass 64-bit
// values in one register, which only holds on amd64 and arm64). Linux has
// native_linux.go, so it's excluded here. When macOS gets a backend, add
// native_darwin.go and exclude darwin the same way.

package platform

import "runtime"

var osName = func() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}()

func native() Platform { return unsupported{} }
