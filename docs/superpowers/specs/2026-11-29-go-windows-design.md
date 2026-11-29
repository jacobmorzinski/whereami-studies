# Go port (Windows) — design

Date: 2026-11-29
Status: draft, awaiting owner approval

Extends [`2026-11-23-whereami-ports-design.md`](2026-11-23-whereami-ports-design.md)
(the shared design for all ports). Everything there applies unless this
document says otherwise.

## Intent

Add a sixth port, **Go**, to the side-by-side study. Same purpose as the
others: show what a simple, idiomatic Go CLI looks like, including how it calls
the OS's native location service. The port follows the shared behavior spec
([`spec/behavior.md`](../../../spec/behavior.md)), passes the shared
conformance cases, and has its own README with an **Anatomy** walkthrough, a
`docs/comparison.md` column and a `PROGRESS.md` row.

## Goals

- `go/`: one standalone Go module, structured so that Windows, Linux and
  macOS backends can each be added as one file without touching the rest.
- **This round: Windows only.** A live Windows backend; every other OS builds
  and reports `platform_unsupported` for location.
- Passes all of `spec/cases.json` on Windows via `pwsh conformance/run.ps1 -Port go`.
- Manual Windows live check (location allowed, and *Let desktop apps access
  your location* off), recorded in `PROGRESS.md`.
- README Anatomy section; Go column in `docs/comparison.md`; `go` row in
  `PROGRESS.md`; `go` entry in `conformance/ports.json`; root README layout
  table and intro list mention Go.

## Non-goals

- Linux and macOS backends (later milestones, same as the other ports had).
- 32-bit Windows (386).
- Shell completions. `completions` is reserved and gives the standard
  "not available in this port" error, exit 2 (`"completions": false` in
  `ports.json`).
- Packaging, release builds, cross-compiled artifacts.

## Anti-goals

- A hand-rolled argument parser (the shared design forbids it).
- WinRT reached through a third-party COM helper (`go-ole`, `winrt-go`): the
  owner chose by-hand calls so the COM mechanics stay visible.
- Windows code that leaks outside the Windows file(s): `cli`, `app` and
  `model` must build and test on any OS.

## Constraints

- Development machine: Windows 11, Go 1.25.5 installed. Target the Go version
  in `go.mod` as `go 1.25`.
- Windows location for unpackaged desktop apps needs *Location services* and
  *Let desktop apps access your location* turned on.

## Approaches considered

Two choices were open; the rest followed from the shared design.

**CLI library**

| | Option | Trade-off |
|---|---|---|
| **A (chosen)** | `github.com/spf13/pflag` | GNU-style flags with an API almost identical to stdlib `flag`; interspersed flags and positionals (needed for the `Paris --json` case); `BoolP` for `-v`/`-h`. Small, fits a single-command tool. No completion generation. |
| B | `github.com/spf13/cobra` | The Go ecosystem's usual CLI framework (kubectl, gh, Hugo); free completions. Subcommand-centric, heavy for one command; `completions` would become a real subcommand. |
| C | `github.com/alecthomas/kong` | Struct-tag declarative, like Rust's clap derive. Less common in Go, so less representative. |

Stdlib `flag` was ruled out: it stops at the first positional, so `Paris --json`
would treat `--json` as an address word, and fixing that means hand-parsing.

**Windows binding (by hand, per owner)**

| | Option | Trade-off |
|---|---|---|
| **A (chosen)** | `golang.org/x/sys/windows` + `syscall.SyscallN` on vtable slots | Go team's own package; we declare the vtables, GUIDs, HSTRING handling, `RoActivateInstance`/`RoGetActivationFactory` and `Release` ourselves. Mirrors `original/whereami/src/platform/windows.zig` and the Java port's FFM code closely. |
| B | `github.com/go-ole/go-ole` | Ready-made `IUnknown`/`IInspectable`/HSTRING helpers; less code, but hides the COM mechanics that are the interesting part. |

Owner picked **pflag + x/sys/windows**.

## Design

### Layout

```
go/
  go.mod, go.sum          module `whereami` (local module path; no remote)
  main.go                 package main: parse → app.Run → print → os.Exit
  internal/
    model/                Location, Address, GeocodeResult, error kinds
    cli/                  pflag setup, validation, Request, human + JSON output, exit codes
    app/                  Run(req, platform, timeout): the logic, OS-free
    platform/
      platform.go         Platform interface, Native() constructor declaration point, version string
      native_windows.go   Windows backend (the _windows suffix ⇒ built only on Windows;
                          a bare windows.go would build everywhere)
      unsupported.go      //go:build !windows — location and geocode unsupported
  README.md               with Anatomy
```

`internal/` keeps the packages private to the module, the Go idiom for an
application (not a library).

### Per-OS selection

Go's build constraints. `native_windows.go` is compiled only on Windows by its
filename suffix alone. `unsupported.go` carries `//go:build !windows`. Each
file defines the same unexported constructor (for example `func native()
Platform`) and the OS name for the version string (`whereami 0.4.0 (windows)`).
Adding Linux later = add `native_linux.go` and change the tag to
`//go:build !windows && !linux`; macOS likewise with `native_darwin.go`.

Windows-only dependencies (`golang.org/x/sys/windows`) are imported only from
`native_windows.go` and `com_windows.go`, so other OSes never compile them (they still appear in `go.mod`;
that's normal Go).

### Platform interface

```go
type Platform interface {
    GetLocation(ctx context.Context) (model.Location, error)
    ReverseGeocode(lat, lon float64) (*model.Address, error) // nil = no address
    Geocode(query string) (*model.GeocodeResult, error)      // nil = no match
}
```

Errors are Go `error` values: sentinel errors in `model`
(`ErrPermissionDenied`, `ErrLocationUnavailable`, `ErrTimeout`,
`ErrPlatformUnsupported`, `ErrAddressNotFound`), matched with `errors.Is`;
anything else maps to `unknown_error` with its message as the name in
`Error: unexpected error (<name>)`.

Windows and `unsupported.go` alike: `ReverseGeocode` returns `nil, nil`
(so `--at` gives the "no address found" warning and exit 0); `Geocode`
returns `ErrPlatformUnsupported` (as the original). `unsupported.go`'s
`GetLocation` also returns `ErrPlatformUnsupported`.

`ErrPlatformUnsupported` has two stderr messages ("location is not supported
on this platform yet." vs "address lookup is not supported on this
platform."). `app` picks the message by which call failed, not by the error
value.

### Timeout

`app.Run` creates `context.WithTimeout(10 s)` and passes it to
`GetLocation`. The Windows backend runs the blocking COM work in a goroutine
that sends its result on a buffered channel, and `select`s between that
channel and `ctx.Done()`; on `ctx.Done()` it returns `ErrTimeout` and leaves
the goroutine behind (the process exits right after, as in the Rust port).
The whole request (access check + fix) is bounded, matching the original.

### Windows backend (by hand)

- The COM goroutine calls `runtime.LockOSThread()` (COM apartment state is
  per OS thread) and `RoInitialize(RO_INIT_MULTITHREADED)`.
- Activate `Windows.Devices.Geolocation.Geolocator` via HSTRING class name
  (`WindowsCreateString`/`WindowsDeleteString` from `combase.dll`, loaded with
  `windows.NewLazySystemDLL`).
- `RequestAccessAsync` (statics interface) → wait → status ≠ Allowed ⇒
  `ErrPermissionDenied`.
- Set `DesiredAccuracy = High`; `GetGeopositionAsyncWithAgeAndTimeout(0, timeout)`
  → wait → `Coordinate` → `Latitude`, `Longitude`, `Accuracy`.
- Waiting on `IAsyncOperation`: poll `IAsyncInfo.Status` (QueryInterface for
  `IAsyncInfo`) every 50 ms, like Zig and Java. The poll loop also checks the
  context so it stops promptly.
- Vtables are Go structs of `uintptr` slots in interface order
  (IUnknown → IInspectable → interface methods); calls go through
  `syscall.SyscallN(slot, this, args...)`. Every acquired interface pointer is
  `Release`d (`defer`).
- HRESULT mapping as the Rust port's `map_hresult`: `E_ACCESSDENIED`
  (0x80070005) ⇒ permission denied, `HRESULT_FROM_WIN32(ERROR_TIMEOUT)`
  (0x800705B4) ⇒ timeout, anything else ⇒ location unavailable. The mapping
  applies both to failed call HRESULTs **and** to an operation that finishes
  with `AsyncStatus.Error`: read `IAsyncInfo.ErrorCode` and map that (as the
  Java port does). Timeout and most permission failures arrive this way.
- `RoInitialize`: `S_OK` and `S_FALSE` are success; `RPC_E_CHANGED_MODE` is
  tolerated (the thread already has an apartment); anything else ⇒
  location unavailable.
- **Primary reference: the Java port's `WindowsPlatform`** (`java/platform/.../windows/`)
  for slot order, IIDs, enum values and error handling. Use
  `original/whereami/src/platform/windows.zig` for orientation only: it sets
  `DesiredAccuracy` to 0 (that's `Default`; `High` is 1), calls plain
  `GetGeopositionAsync`, and doesn't read `IAsyncInfo.ErrorCode`.
- Supported architectures: amd64 and arm64. 386 is out of scope (`SyscallN`
  passes the 64-bit `TimeSpan` as one word there).

### CLI

pflag `FlagSet` with `ContinueOnError`; flags `--json`, `--mock`, `--at`
(string), `--version`/`-v`, `--help`/`-h`. Parse errors and the extra rules
(mutually exclusive `--mock`/`--at`, address with either, empty address,
`completions`, coordinate syntax and range) print to stderr and exit 2. Help
goes to stdout, exit 0.

Coordinate parsing: `strings.Cut` at the first comma, `strings.TrimSpace`,
`strconv.ParseFloat(s, 64)`, then reject what the spec forbids that
`ParseFloat` accepts: `NaN`/`Inf` (check `math.IsNaN`/`IsInf`, and reject
the words `inf`/`infinity`/`nan` even if ParseFloat's result were finite),
hex floats (`0x…`), and underscores (ParseFloat accepts `_` only with base
prefixes, but check). `ParseFloat` is locale-independent already.

JSON: `encoding/json` with struct tags (`json:"postal_code"`), one line,
`SetEscapeHTML(false)` so addresses with `&` print as-is. `address` is a
pointer so it encodes as `null`.

Human output exactly as the spec (`%.4f`, `%.0f`).

### Tests

- `go test ./...` on any OS: `cli` (argument cases, coordinate syntax table),
  `app` (with a fake `Platform`), output formatting.
- `com_windows.go`: unit tests of the HRESULT mapping and async polling (file `com_windows_test.go`, Windows only).
- Conformance via `pwsh conformance/run.ps1 -Port go`.

### Build and conformance entry

`ports.json`:

```json
"go": {
  "path": "go/out/whereami",
  "build": "go build -C go -o out/whereami.exe .",
  "features": { "completions": false },
  "linux": { "path": "go/out/whereami", "build": "go build -C go -o out/whereami ." }
}
```

`run.ps1` uses the top-level entry; only `conformance/run.sh` reads the
`linux` entry, so `bash conformance/run.sh --port go` can run mock/usage
conformance on Linux before a Linux backend exists (location reports
`platform_unsupported`). Neither runner executes `build`; it's shown when the
binary is missing. `.gitignore` gets `go/out/`.

## Decided by the owner

- Add a Go port; Windows now, designed for Linux and macOS later.
- CLI library: `spf13/pflag`.
- Windows: by-hand COM with `golang.org/x/sys/windows`.

## Calls made in this design (owner can override)

- Module path `whereami`; packages under `internal/`; `main.go` at module root.
- Sentinel `error` values + `errors.Is`, not a custom error enum type.
- `context.Context` for the timeout; goroutine + `select` for the bound.
- Async completion by polling `IAsyncInfo.Status` (50 ms), not a
  `Completed` handler (a handler would need a hand-built COM object with its
  own vtable — more code, same result).
- A `linux` entry in `ports.json` now, for mock conformance only.
- Milestones on local branches as before: `go-m1-scaffold` (cli + model +
  stubs, mock/usage cases pass), `go-m2-windows`, `go-m3-docs`.

## Left to the builder

- Exact pflag and x/sys versions.
- Internal file names within packages; whether output lives in `cli` or its
  own package.
- How the vtable structs are laid out in Go (one struct per interface vs a
  slot-index constant table), as long as it reads clearly in the Anatomy.
