# Go milestone 4: Linux backend over GeoClue2 (godbus)

A short design (approved 2026-11-29). Follows the Rust reference
([`2026-11-26-rust-linux-geoclue-design.md`](2026-11-26-rust-linux-geoclue-design.md),
[`rust/src/platform/linux.rs`](../../../rust/src/platform/linux.rs)), the Go
Windows design ([`2026-11-29-go-windows-design.md`](2026-11-29-go-windows-design.md))
and [`spec/behavior.md`](../../../spec/behavior.md), including "Linux fix
selection (extension)".

## Intent

The Go port gets a real location on Linux by asking GeoClue2 over the system
D-Bus. It has the same conversation and behavior as the other five ports, and
it's written the way a Go developer would write it. This finishes the Linux
column in PROGRESS.

## Goals / non-goals

- `whereami` on Linux prints the GeoClue position (dev machine: static source
  42.3958, -71.1473, accuracy 10 m), both human and `--json`.
- Errors map as in the other ports. The whole request is bounded by 10 s.
- Non-goals: geocoding on Linux (it stays unsupported); macOS; any change to
  Windows behavior.
- Anti-goal: a Linux build that needs any Windows code or target.

## Approaches

1. **`github.com/godbus/dbus/v5` with its plain `Object.Call` /
   `AddMatchSignal` / `Signal(ch)` API (picked).** It's the de facto Go
   D-Bus library and pure Go, with no C library and no code generation. The
   calls stay visible, in the spirit of the by-hand COM on Windows. The README
   and `docs/comparison.md` already named it as the plan.
2. Speaking the D-Bus wire protocol by hand: that's a project of its own.
3. Running `gdbus` as a subprocess: it wouldn't show how Go talks to D-Bus.

## Decisions

- New `go/internal/platform/native_linux.go`, compiled only on Linux because
  of its `_linux` suffix. It defines `native()` and `osName = "linux"`.
  `native_other.go`'s constraint becomes
  `//go:build !linux && (!windows || !(amd64 || arm64))`, and its comment is
  updated to match.
- godbus is imported only from Linux files. The other OSes never compile it,
  though it still appears in `go.mod`/`go.sum`, which is normal Go. `go.mod`
  stays at `go 1.25`: pick a godbus version that doesn't raise it (same idea
  as the x/sys pin).
- The conversation is the same as Rust's. Connect to the system bus →
  `Manager.CreateClient` → set `DesktopId = "whereami"` and
  `RequestedAccuracyLevel = uint32(8)` → match `LocationUpdated` **on our
  client's path only** and subscribe a channel *before* `Start` → read
  `Latitude`, `Longitude` and `Accuracy` from each update's new location path
  (skip unreadable updates) → after the first fix, wait 250 ms, clamped to
  the deadline minus 50 ms, then return the smallest accuracy (on a tie, the
  earlier fix) → `Stop` on every path, with a short time limit of its own →
  close the connection.
- **Timeout (Claude's call):** godbus takes a `context.Context`
  (`CallWithContext`) and delivers signals on a Go channel. So `GetLocation`
  uses `select` on `ctx.Done()` directly and doesn't need the `Bounded`
  goroutine the Windows backend needs.
- Errors use the existing sentinels: a D-Bus error whose name contains
  `AccessDenied` (including from `CreateClient`) → `ErrPermissionDenied`.
  No bus, or any other failure → `ErrLocationUnavailable` (wrapping with
  detail is allowed). No fix by the deadline → `ErrTimeout`. The function
  never panics.
- Pure helpers with tests in `linux_test.go` (Linux only): error name →
  sentinel, and best fix from a channel with an injected deadline. These are
  the same cases as the C#/F# tests.
- Reverse geocode → `nil, nil`. Geocode → `ErrPlatformUnsupported`.
- Docs: the Go README (platform table, Linux build/run lines, an Anatomy
  entry for `native_linux.go`, installing `assets/whereami.desktop` to
  `~/.local/share/applications/`); the Linux binding and per-OS selection
  rows in `docs/comparison.md`; PROGRESS (Go Linux ✅ plus a dated note after
  the live checks).

## Verification

- `go test -C go ./...` and `go vet` pass on Linux.
  `bash conformance/run.sh --port go` passes 29/0/0.
- `GOOS=windows GOARCH=amd64 go vet -C go ./...` still passes. This is a
  short-term cross-check only.
- Probes: with no system bus (for example
  `DBUS_SYSTEM_BUS_ADDRESS=unix:path=/nonexistent`), it gives a fast
  `location_unavailable` with only the spec's stderr.
- The user's three live checks, recorded in PROGRESS: location on → the static
  position, human and JSON, exit 0; GNOME location off → `permission_denied`,
  exit 1; desktop file removed → record what happens.

## Left to the builder

The godbus version, helper names, whether the GeoClue constants and calls get
their own file (`geoclue_linux.go`), and how the signal channel is buffered.
