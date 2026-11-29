# whereami — Go

A Go port of [whereami](https://github.com/georgemandis/whereami). It asks
the operating system's own location service where you are. Behavior is defined
by [`spec/behavior.md`](../spec/behavior.md).

| | |
|---|---|
| Windows | ✅ `Windows.Devices.Geolocation`, called **by hand** through COM vtables with [`golang.org/x/sys/windows`](https://pkg.go.dev/golang.org/x/sys/windows) |
| Linux | ✅ GeoClue2 over the system D-Bus via [`godbus/dbus`](https://github.com/godbus/dbus) |
| macOS | stub (planned: CoreLocation) |

## Build, run, test

Windows (PowerShell), from the repo root:

```powershell
go build -C go -o out/whereami.exe .
go/out/whereami.exe --json
go test -C go ./...
pwsh conformance/run.ps1 -Port go
```

Linux, from the repo root:

```bash
go build -C go -o out/whereami .
go/out/whereami --json
go test -C go ./...
bash conformance/run.sh --port go
```

Live location on Linux needs GeoClue2 running and location services on
(GNOME: *Settings → Privacy → Location*). As the original does, install the
desktop file that matches the `DesktopId` we send:

```bash
cp assets/whereami.desktop ~/.local/share/applications/
```

Live location on Windows needs *Settings → Privacy & security → Location*
with *Location services* and *Let desktop apps access your location* on.

## Anatomy

Read the files in this order. Each one does a single job.

### 1. [`go.mod`](go.mod): the project file

A Go *module* is a directory tree with a `go.mod` at the top. It names the
module (`whereami`, a local name, since this module is never imported by
anyone else), the language version (`go 1.25`) and the dependencies, which
`go get` adds and `go.sum` pins by hash:

- [`github.com/spf13/pflag`](https://github.com/spf13/pflag): GNU-style flags.
- [`golang.org/x/sys`](https://pkg.go.dev/golang.org/x/sys): the Go team's
  low-level OS package (the `x/` repos are official but outside the standard
  library).
- [`github.com/godbus/dbus/v5`](https://github.com/godbus/dbus): a pure-Go
  D-Bus client, for the Linux backend. The `/v5` is part of the import path:
  from version 2 on, a Go module puts its major version in its path.

There is no build script. `go build` finds the packages by following imports
from `main.go`. Packages under [`internal/`](internal) can only be imported
from inside this module: that's Go's way of saying "this is an app, not a
library".

### 2. [`main.go`](main.go): the entry point

`package main` plus `func main()` is a program. It's just the wiring:

1. `cli.Parse(os.Args[1:])`. A `*cli.UsageError` means print it and exit 2.
2. Help and version are printed straight away.
3. `app.Run(req, platform.Native(), app.Timeout)` does the work and *returns*
   the output text and exit code instead of printing.
4. Print, then `os.Exit(code)`.

Go has no exceptions. A function that can fail returns an `error` as its
last result, and the caller checks `if err != nil`. `errors.As` asks
whether an error is (or wraps) a particular type.

### 3. [`internal/model/model.go`](internal/model/model.go): the data

Plain structs (`Location`, `Address`, `GeocodeResult`). The *struct tags*
(`` `json:"postal_code"` ``) tell `encoding/json` what to call each field.

The ways things fail are *sentinel errors*: package-level values such as
`ErrTimeout = errors.New("timeout")`. A backend can return one as is or wrap
it with detail (`fmt.Errorf("%w (…)", ErrLocationUnavailable)`), and callers
test with `errors.Is(err, model.ErrTimeout)`, which looks through the
wrapping. `JSONKey` maps each one to its `--json` key.

### 4. [`internal/output/output.go`](internal/output/output.go): formatting

`fmt.Fprintf(&b, "%.4f", x)` gives fixed decimals for the human output. For
JSON, a private struct with `Address *model.Address` encodes a nil pointer
as `null`. The encoder has `SetEscapeHTML(false)`: by default Go turns `&`,
`<` and `>` into `\u0026` and friends, which is valid JSON but not what the
other ports print.

### 5. [`internal/cli/cli.go`](internal/cli/cli.go): argument parsing

Go's standard `flag` package stops at the first word that isn't a flag, so
`whereami Paris --json` would look up the address "Paris --json". The spec
says not to hand-roll a parser, so this port uses **pflag**, the drop-in
replacement most Go CLIs use (cobra is built on it). It reads flags anywhere
on the line and supports `-v`/`--version` pairs.

- Each flag is bound to a variable: `fs.StringVar(&f.mock, "mock", "", "…")`.
  A word in backquotes in the usage text (`` `LAT,LON` ``) becomes the
  value's name in `--help`.
- `ContinueOnError` plus `SetOutput(io.Discard)` makes pflag return its
  errors instead of printing and exiting, so every mistake becomes a
  `*UsageError` that `main` prints the same way.
- `--help` is defined as an ordinary flag. Otherwise pflag answers it with
  the special error `pflag.ErrHelp`.
- `fs.Changed("mock")` tells "given" from "not given", since an empty string
  is also a possible value.
- `ParseCoord` uses `strconv.ParseFloat`, which is locale-independent but
  accepts `inf`, `NaN`, hex floats (`0x1p4`) and, with a base prefix,
  underscores. The spec allows none of those, so they're rejected first.

The result is a `Request` with a `Mode` (an `iota` constant: `ModeCurrent`,
`ModeMock`, …). Go has no enums with data attached, so `Coords` and `Address`
are plain fields used by the modes that need them.

### 6. [`internal/app/app.go`](internal/app/app.go): the logic

`Run(req, p, timeout) Outcome` is the whole program's behavior: which mode,
what to print, which exit code. `p` is a `platform.Platform`, an
*interface*. Go interfaces are satisfied implicitly: any type with those
three methods is one, without saying so. So the tests in
[`app_test.go`](internal/app/app_test.go) define a small `fake` struct that
returns whatever each test needs, and exercise every error path (permission
denied, timeout, address not found) without touching the OS.

`Run` creates the 10-second deadline with `context.WithTimeout` and hands
the `context.Context` down. Passing a context as the first argument is how
Go says "here is your deadline and cancel signal".

### 7. [`internal/platform/platform.go`](internal/platform/platform.go): choosing the OS

The `Platform` interface, `Native()`, `Version`, and `Bounded`.

Go chooses per-OS code by **file name**. A file whose name ends in
`_windows.go` (or `_linux.go`, `_darwin.go`, …) is compiled only for that
OS. A file can also say so in a `//go:build` line at the top, a boolean
expression over OS and architecture names. This port uses both:

- [`native_windows.go`](internal/platform/native_windows.go) and
  [`com_windows.go`](internal/platform/com_windows.go): Windows only, by name.
  The underscore matters: a file named just `windows.go` is built on every
  OS. Both also say `//go:build amd64 || arm64`, because the hand-written
  calls pass 64-bit values in one register, which isn't true on 32-bit
  Windows.
- [`native_linux.go`](internal/platform/native_linux.go) and
  [`geoclue_linux.go`](internal/platform/geoclue_linux.go): Linux only, by
  name. They're the only files that import godbus, so no other OS builds it.
- [`native_other.go`](internal/platform/native_other.go): starts with
  `//go:build !linux && (!windows || !(amd64 || arm64))`, so it picks the
  stand-in everywhere else (macOS, for now), 32-bit Windows included.
- [`unsupported.go`](internal/platform/unsupported.go): the stand-in itself.
  It has no constraint, so tests on any OS can use it.

`native_windows.go`, `native_linux.go` and `native_other.go` define the same
unexported `native()` function and `osName`, and exactly one of them is
compiled. Adding macOS will mean adding `native_darwin.go` and excluding
darwin in `native_other.go`'s line. Nothing else changes.

`Bounded(ctx, query)` is the timeout, in the usual Go shape: run the blocking
call in a goroutine, have it send its result on a channel, and `select` on
that channel and `ctx.Done()`, whichever comes first. If the deadline wins,
the goroutine is left behind and the process exits right after. The channel
has room for one value so the late goroutine can still send and finish.

### 8. [`internal/platform/com_windows.go`](internal/platform/com_windows.go): COM by hand

Go has no WinRT bindings (there's no equivalent of Rust's `windows` crate or
C#'s projection), so, like the Java port, this one calls WinRT by hand. It
mirrors [`windows.zig`](../original/whereami/src/platform/windows.zig) closely.

| By hand | How it looks in Go |
|---|---|
| A COM object pointer points at a pointer to its vtable | `type comObj struct{ vtbl *[64]uintptr }`; we hold `*comObj` |
| Call method number *n* | `syscall.SyscallN(o.vtbl[n], this, args...)` in `comObj.call` |
| Out-parameters | `var out *comObj; o.call(slot, uintptr(unsafe.Pointer(&out)))` |
| `RoInitialize`, `WindowsCreateString`, `RoActivateInstance`, … | `windows.NewLazySystemDLL("combase.dll").NewProc(…)`, loaded on first use |
| GUIDs | `windows.GUIDFromString("{…}")` |
| `Release` every object | `defer x.release()` right after getting it |
| HRESULT checks | `check(hr)` turns a negative HRESULT into an `hresultError`; `mapHRESULT` maps it to whereami's errors |

Two Go-specific details:

- **`//go:uintptrescapes`** on `call`. A `uintptr` is just a number: it
  doesn't keep what it points to alive, and the runtime moves goroutine
  stacks when they grow or shrink, so a pointer turned into a `uintptr` is
  normally not safe to keep. This directive (the same one `x/sys` puts on
  its own `Proc.Call`) tells the compiler to put what those arguments point
  to on the heap and keep it alive until the call returns.
- **`awaitAsync`** polls `IAsyncInfo.Status` every 50 ms, as Zig and Java
  do, and `select`s on `ctx.Done()` between polls. When an operation ends in
  the *Error* state, the real HRESULT is in `IAsyncInfo.ErrorCode`. That's
  how a timeout or a revoked permission actually arrives.

The tests in [`com_windows_test.go`](internal/platform/com_windows_test.go)
build a fake async operation **in Go**: an array of function pointers made
with `syscall.NewCallback`, so the real `awaitAsync` code runs against
statuses and error codes the test chooses.

### 9. [`internal/platform/native_windows.go`](internal/platform/native_windows.go): calling the OS

The same four steps as the Java port's `WindowsPlatform`:

1. `RoGetActivationFactory` for `IGeolocatorStatics`, then
   `RequestAccessAsync`. Anything but *Allowed* is permission denied.
2. `RoActivateInstance` (`new Geolocator()`), `QueryInterface` for
   `IGeolocator`, set `DesiredAccuracy` to `High`.
3. `GetGeopositionAsyncWithAgeAndTimeout(0, time left)` and wait.
4. `GetResults` → `Coordinate` → `Latitude`, `Longitude`, `Accuracy`.

COM keeps its *apartment* (threading state) per OS thread, but the Go
scheduler moves goroutines between threads. So the query starts with
`runtime.LockOSThread()`, which pins it to one thread from `RoInitialize`
to `RoUninitialize`.

One correction compared with the Zig original: it passes 0 for
`DesiredAccuracy`, which is `PositionAccuracy.Default`. `High` is 1. (The
Java port had copied the 0 and now passes 1 too.)


### 10. [`internal/platform/geoclue_linux.go`](internal/platform/geoclue_linux.go): the parts without a bus

GeoClue2's service, path and interface names, plus three small functions
that [`geoclue_linux_test.go`](internal/platform/geoclue_linux_test.go)
tests with no D-Bus at all:

- `mapErr` turns a godbus error into whereami's: a `dbus.Error` whose `Name`
  contains `AccessDenied` is permission denied, an expired context is a
  timeout, anything else is location unavailable. `errors.As` finds the
  `dbus.Error` even when it's wrapped.
- `locationPath` decides whether a signal is ours. godbus sends **every**
  signal the connection receives to the one channel you give it (including
  the bus's own `NameAcquired`), so we check the sender's object path, the
  signal name, and that the second argument is an object path. That's a
  *type assertion*, `sig.Body[1].(dbus.ObjectPath)`, with the `, ok` form
  that reports a mismatch instead of panicking.
- `bestFix` is the [Linux fix selection](../spec/behavior.md) rule: wait for
  the first fix, keep listening 250 ms (ending 50 ms before the deadline),
  return the most accurate. It's a `for` loop around a `select` over three
  channels: the fixes, a `time.Timer` for the window, and `ctx.Done()`.

### 11. [`internal/platform/native_linux.go`](internal/platform/native_linux.go): calling GeoClue2

The same conversation as the Rust port and the Zig original, on a private
system-bus connection (`dbus.ConnectSystemBus`, closed by `defer`):

1. `Manager.CreateClient` returns our client's object path.
2. Set its `DesktopId` (`"whereami"`) and `RequestedAccuracyLevel` (8,
   *exact*) through `org.freedesktop.DBus.Properties.Set`. The value has to
   be wrapped in a `dbus.Variant`, and the Go type picks the D-Bus type:
   `uint32` is `u`, which GeoClue requires. A plain `int` would be `i` and
   would be rejected.
3. Add a match rule for our client's `LocationUpdated` and hand godbus a
   channel, **before** `Start`, so the first update can't be missed.
4. `Start`. A goroutine reads the signals, reads `Latitude`, `Longitude` and
   `Accuracy` from each new location object, and sends the fixes to
   `bestFix`.
5. `Stop`, deferred, on every path.

godbus has no generated proxies. A call is
`obj.CallWithContext(ctx, "interface.Method", 0, args...)`, then `.Store(&out)`
for the reply. As on Windows, the calls stay visible.

Every call takes the request's `ctx`, so the 10-second deadline reaches each
step directly. That's why this backend doesn't use `Bounded`. There are two
exceptions:

- **Connecting** takes no context, so `connect` runs it in a goroutine and
  `select`s on `ctx.Done()`, the same shape as `Bounded`. godbus does offer
  `dbus.WithContext(ctx)` for this, but that closes the connection as soon
  as `ctx` ends, and then `Stop` could never be sent.
- **`Stop`** gets a fresh 500 ms context, because by the time it runs the
  request's context may already be over. `bestFix` gives up 50 ms before the
  deadline, so there's time for it.

Once the deadline has passed, `queryErr` reports a failure that isn't a
D-Bus error reply (a read cut short, say) as a timeout.

## What macOS will need

`native_darwin.go` calling CoreLocation through the Objective-C runtime
(cgo, or a pure-Go library such as `purego`), with a run loop on a locked OS
thread and an `Info.plist` for permission.
