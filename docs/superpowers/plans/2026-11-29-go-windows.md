# Go Port (Windows) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A Go `whereami` in `go/` that passes `spec/cases.json` on Windows and reports live location through by-hand WinRT calls, with an Anatomy walkthrough a reader can compare with the other five ports.

**Architecture:** Same shape as the Rust port, in idiomatic Go: plain structs for the model, sentinel `error`s matched with `errors.Is`, `spf13/pflag` for parsing, `encoding/json` for output, `context.Context` for the 10 s bound. `app.Run(req, platform, timeout)` returns an `Outcome` (text + exit code), so all CLI behavior is tested with a fake platform. Per-OS code is chosen by Go's file-name build constraints: `windows.go`/`com_windows.go` on Windows, `unsupported.go` (`//go:build !windows`) elsewhere.

**Tech Stack:** Go 1.25 (installed: 1.25.5, windows/amd64), `github.com/spf13/pflag` (latest v1), `golang.org/x/sys/windows` (latest), stdlib `testing`.

**Spec:** `docs/superpowers/specs/2026-11-29-go-windows-design.md`, which extends `docs/superpowers/specs/2026-11-23-whereami-ports-design.md`; strict contract `spec/behavior.md` + `spec/cases.json`. Behavior already settled lives in the Rust port (`rust/src/app.rs`, `cli.rs`, `output.rs`). The Windows COM reference is the Java port's `java/platform/src/main/java/whereami/platform/windows/WindowsPlatform.java` (slots, IIDs, async handling), **except** `POSITION_ACCURACY_HIGH`: Java and Zig use 0, which is `Default`; `High` is **1**.

## Global Constraints

- Version output: `whereami 0.4.0 (<os>)\n` for `--version` and `-v`; `<os>` is `windows`, `linux`, `macos` (map `runtime.GOOS` `darwin` → `macos`).
- Exit codes: 0 success (including `--at` with no address), 1 runtime error, 2 usage error. Usage errors go to stderr only, never JSON on stdout.
- Human output, exact, LF only: `Location: %.4f, %.4f\n`, `Accuracy: %.0fm\n` (omitted for `--at` and address lookups), `Address: <non-empty fields joined by ", ">\n`.
- JSON: one line + `\n`; keys `latitude`, `longitude`, `accuracy`, `address` (`null` or `street`, `city`, `state`, `postal_code`, `country`); errors `{"error":"<key>"}`. `SetEscapeHTML(false)`.
- stderr messages match `rust/src/app.rs` word for word (permission denied, unavailable, timeout, location unsupported, address unsupported, address not found, `--at` warning). Unknown errors: `Error: unexpected error (<err.Error()>)\n`, key `unknown_error`.
- Coordinates: `strings.Cut` at the first comma, trim spaces, `strconv.ParseFloat(_, 64)`; reject non-finite results, any `inf`/`infinity`/`nan` spelling, hex (`0x`/`0X` after an optional sign) and `_`. `--mock` not range-checked; `--at` within −90..90 / −180..180 inclusive.
- `completions` as the first positional → stderr `completions are not available in this port`, exit 2.
- 10-second bound on the whole location request (access check + fix), holding even if the OS call never returns.
- No hand-rolled parser: grammar beyond `cases.json` is pflag's. Help goes to stdout, exit 0.
- Packages under `go/internal/`; `cli`, `app`, `model`, `output` import nothing OS-specific. `go vet ./...` and `gofmt -l .` clean.
- Supported: windows/amd64 and windows/arm64. Not 386.
- Don't modify `original/` or any other port.
- Git: local only. One branch per milestone off `main` (`go-m1-scaffold`, `go-m2-windows`, `go-m3-docs`), merged with `git merge --no-ff` once its checks pass. Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

- **The OS async call fails rather than returning a failed HRESULT** (timeout, access revoked mid-request). The operation reports `AsyncStatus.Error`; the code must read `IAsyncInfo.ErrorCode` and map it, not report "unavailable" for everything. Covered by `TestAwaitAsyncErrorCodeMapped` (Task 4).
- **A platform call that never returns.** `GetLocation` must still return `ErrTimeout` at the deadline. Covered by `TestBoundedTimesOut` (Task 3).
- **`Paris --json` and other flags after words.** pflag must keep interspersed parsing on (its default), and `--json` must not join the address. Covered by `TestFlagAfterAddress` (Task 2) and case `address-unsupported-json`.
- **Coordinate spellings `ParseFloat` accepts but the spec forbids** (`Inf`, `+Infinity`, `NaN`, `0x1p4`, `1_0`). Covered by `TestParseCoordRejects` (Task 2).
- **An address with `&`, `<`, quotes or non-ASCII in JSON.** It must stay valid, round-trip, and not become `&`. Covered by `TestJSONEscapesAddress` (Task 1).

---

## File Structure

```
go/
  go.mod                          module whereami; go 1.25
  main.go                         package main: cli.Parse → app.Run → print → os.Exit
  README.md                       Task 6
  internal/
    model/model.go                Location, Address, GeocodeResult, sentinel errors, JSONKey
    output/output.go              Human, JSON, JSONError
    cli/cli.go                    Mode, Request, UsageError, Parse, ParseCoord, Usage
    app/app.go                    Outcome, Run
    platform/platform.go          Platform interface, Native(), Version, Bounded
    platform/unsupported.go       //go:build !windows
    platform/windows.go           Windows backend (stub in Task 3, real in Task 5)
    platform/com_windows.go       combase procs, comObj, call/release/queryInterface, mapHRESULT, awaitAsync
```

Tests sit next to their files as `*_test.go`; Windows-only tests are `*_windows_test.go`.

---

## Milestone 1 — branch `go-m1-scaffold`

### Task 1: Module, model, output

**Files:**
- Create: `go/go.mod`, `go/internal/model/model.go`, `go/internal/output/output.go`
- Test: `go/internal/model/model_test.go`, `go/internal/output/output_test.go`
- Modify: `.gitignore` (add `go/out/`)

**Interfaces:**
- Produces (`model`):
  - `type Location struct { Latitude, Longitude, Accuracy float64 }` (accuracy in meters; 0 for user-given coordinates)
  - `type Address struct { Street, City, State, PostalCode, Country string }` with JSON tags `street`, `city`, `state`, `postal_code`, `country`
  - `type GeocodeResult struct { Location Location; Address Address }`
  - `var ErrPermissionDenied, ErrLocationUnavailable, ErrTimeout, ErrPlatformUnsupported = errors.New(...)` (messages: `permission denied`, `location unavailable`, `timeout`, `platform unsupported`)
  - `func JSONKey(err error) string` → `permission_denied` / `location_unavailable` / `timeout` / `platform_unsupported` via `errors.Is`; anything else `unknown_error`
- Produces (`output`):
  - `func Human(loc model.Location, addr *model.Address, showAccuracy bool) string`
  - `func JSON(loc model.Location, addr *model.Address) string` (one line + `\n`)
  - `func JSONError(key string) string` → `{"error":"<key>"}\n`

- [ ] **Step 1: Create the branch and module.** `git switch -c go-m1-scaffold`; in `go/` run `go mod init whereami` and set `go 1.25`. Add `go/out/` to `.gitignore`.
- [ ] **Step 2: Write the failing tests.**
  - `TestJSONKey`: each sentinel → its key; `fmt.Errorf("x: %w", model.ErrTimeout)` → `timeout`; `errors.New("boom")` → `unknown_error`.
  - `TestHumanWithAccuracy`: `{40.7128, -74.0060, 0}`, nil, true → `"Location: 40.7128, -74.0060\nAccuracy: 0m\n"`.
  - `TestHumanAddressSkipsEmpty`: `{38.8977, -77.0366, 5}`, `{Street:"1600 Pennsylvania Ave NW", City:"Washington", PostalCode:"20500", Country:"US"}`, false → `"Location: 38.8977, -77.0366\nAddress: 1600 Pennsylvania Ave NW, Washington, 20500, US\n"`.
  - `TestJSONNullAddress`: unmarshal `JSON({40.7128,-74.006,0}, nil)` into `map[string]any` → `latitude` 40.7128, `longitude` -74.006, `accuracy` 0, `address` nil (key present); output ends with exactly one `\n` and has no other newline.
  - `TestJSONEscapesAddress`: street `5 "Q" & <Co> St\ é` round-trips through `json.Unmarshal`; raw output contains `&` and `é` and not `&`.
  - `TestJSONError`: `JSONError("timeout") == "{\"error\":\"timeout\"}\n"`.
- [ ] **Step 3: Run `go test ./...` in `go/`.** Expected: FAIL (undefined identifiers).
- [ ] **Step 4: Implement `model.go` and `output.go`.** `JSON` encodes a private struct `{Latitude float64 "latitude"; Longitude "longitude"; Accuracy "accuracy"; Address *model.Address "address"}` with `json.NewEncoder` + `SetEscapeHTML(false)` (`Encode` adds the `\n`). `JSONError` the same way with a one-field struct.
- [ ] **Step 5: Run `go test ./...` and `go vet ./...`.** Expected: PASS, vet silent.
- [ ] **Step 6: Commit** `go: module, model and output`.

### Task 2: CLI parsing

**Files:**
- Create: `go/internal/cli/cli.go`
- Test: `go/internal/cli/cli_test.go`

**Interfaces:**
- Consumes: `model.Location`.
- Produces:
  - `type Mode int` with `ModeCurrent`, `ModeMock`, `ModeAt`, `ModeAddress`, `ModeHelp`, `ModeVersion`
  - `type Request struct { Mode Mode; JSON bool; Coords model.Location; Address string }` (`Coords` set for Mock/At, accuracy 0)
  - `type UsageError struct{ Msg string }` with `Error() string`; every usage problem (pflag errors included) is returned as `*UsageError`
  - `func Parse(args []string) (Request, error)` — `args` exclude the program name
  - `func ParseCoord(s string) (lat, lon float64, err error)`
  - `func Usage() string` — help text for stdout

- [ ] **Step 1: Write the failing tests.**
  - `TestParseCoord`: `" 51.5 , -0.1276"` → (51.5, -0.1276); `"-33.8688,151.2093"` → (-33.8688, 151.2093); `"1e1,-2.5E-1"` → (10, -0.25).
  - `TestParseCoordRejects`: each of `"40.7"`, `"abc,def"`, `"1,2,3"`, `"nan,0"`, `"0,inf"`, `"0,-Infinity"`, `"+Inf,0"`, `"NaN,1"`, `"0x1p4,0"`, `"1,-0X10"`, `"1_0,2"`, `"1e999,0"` → error.
  - `TestUsageErrors`: each arg list → `errors.As(err, &*UsageError)`: `--at=91,0`; `--at=0,-180.5`; `--at=1,2 --mock=1,2`; `--mock=1,2 Paris`; `"   "`; `--bogus`; `completions bash` (message contains `completions are not available in this port`); `--json --mock=x`; `-x`.
  - `TestMockHyphenValue`: `--mock=-33.8,151.2` → ModeMock, `Coords.Latitude == -33.8`.
  - `TestAtBoundary`: `--at=90,-180` → ModeAt.
  - `TestAddressJoined`: `350 5th Ave` → ModeAddress, `"350 5th Ave"`.
  - `TestAddressAtSign`: `@home` → ModeAddress `"@home"`.
  - `TestFlagAfterAddress`: `Paris --json` → ModeAddress `"Paris"`, `JSON == true`.
  - `TestJSONFirst`: `--json --mock=1,2` → ModeMock, JSON true.
  - `TestHelpAndVersion`: `--help`, `-h` → ModeHelp; `--version`, `-v` → ModeVersion; `Usage()` non-empty and contains `--mock`.
  - `TestNoArgs`: `[]` → ModeCurrent.
- [ ] **Step 2: Run `go test ./internal/cli/`.** Expected: FAIL (undefined).
- [ ] **Step 3: Add the dependency.** `go get github.com/spf13/pflag@latest` in `go/`.
- [ ] **Step 4: Implement `cli.go`.** A fresh `pflag.NewFlagSet("whereami", pflag.ContinueOnError)` per call (also used by `Usage`), output discarded (`SetOutput(io.Discard)`) so pflag prints nothing itself; flags `--json`, `--mock` (string, `LAT,LON`), `--at` (string, `LAT,LON`), `BoolP("version","v")`, `BoolP("help","h")` defined explicitly so pflag never returns `ErrHelp`. Help/version win once parsing succeeds. Then, in the Rust port's order (`rust/src/cli.rs`): `completions`, coordinate syntax, `--at` range, empty address, address with `--at`/`--mock`, `--at` with `--mock`. Use `fs.Changed("mock")` to tell "given" from "empty". `Usage()` returns a one-line description, `Usage: whereami [flags] [ADDRESS...]`, `fs.FlagUsages()`, the examples from `rust/src/cli.rs` `after_help`, and the credit line with "Go port".
- [ ] **Step 5: Run `go test ./internal/cli/` and `go vet ./...`.** Expected: PASS.
- [ ] **Step 6: Commit** `go: argument parsing with pflag`.

### Task 3: Platform seam, app, main, conformance

**Files:**
- Create: `go/internal/platform/platform.go`, `go/internal/platform/unsupported.go`, `go/internal/platform/windows.go` (stub), `go/internal/app/app.go`, `go/main.go`
- Test: `go/internal/platform/platform_test.go`, `go/internal/app/app_test.go`
- Modify: `conformance/ports.json`

**Interfaces:**
- Consumes: Task 1 and Task 2 types.
- Produces (`platform`):
  - `type Platform interface { GetLocation(ctx context.Context) (model.Location, error); ReverseGeocode(lat, lon float64) (*model.Address, error); Geocode(query string) (*model.GeocodeResult, error) }`
  - `func Native() Platform` (calls the per-OS unexported `native()`)
  - `var Version string` = `"whereami 0.4.0 (" + osName + ")"` (per-OS `osName` const)
  - `func Bounded(ctx context.Context, query func() (model.Location, error)) (model.Location, error)` — runs `query` in a goroutine with a buffered (cap 1) channel; returns its result, or `model.ErrTimeout` when `ctx` is done first (goroutine left behind).
- Produces (`app`):
  - `type Outcome struct { Stdout, Stderr string; Code int }`
  - `func Run(req cli.Request, p platform.Platform, timeout time.Duration) Outcome` (handles Current/Mock/At/Address; Help/Version are main's)
  - `const Timeout = 10 * time.Second`

- [ ] **Step 1: Write the failing tests.**
  - `platform_test.go`: `TestBoundedReturnsResult` (fast query → its Location); `TestBoundedPassesError` (query returns `ErrPermissionDenied` → same); `TestBoundedTimesOut` (query blocks on a channel never closed, ctx 50 ms → `ErrTimeout` within 1 s).
  - `app_test.go`, with a `fake` struct (fields `loc model.Location; locErr error; addr *model.Address; geo *model.GeocodeResult; geoErr error`) — port the eight Rust `app.rs` tests one for one, same inputs and expected strings: `TestCurrentOKHuman`, `TestCurrentPermissionDeniedJSON`, `TestCurrentTimeoutHuman`, `TestCurrentUnsupported`, `TestMockSkipsReverseGeocode`, `TestAtNoAddressWarns`, `TestAddressNotFoundJSON`, `TestAddressFoundNoAccuracy`; plus `TestAddressUnsupported` (geoErr `ErrPlatformUnsupported` → stderr `Error: address lookup is not supported on this platform.\n`, exit 1, JSON key `platform_unsupported`) and `TestUnknownError` (locErr `errors.New("boom")` → stderr `Error: unexpected error (boom)\n`, `{"error":"unknown_error"}`).
- [ ] **Step 2: Run `go test ./...`.** Expected: FAIL (undefined).
- [ ] **Step 3: Implement `platform.go`, `unsupported.go`, stub `windows.go`.** `unsupported.go` (`//go:build !windows`): `GetLocation` and `Geocode` → `ErrPlatformUnsupported`; `ReverseGeocode` → `nil, nil`; `osName` = `macos` if `runtime.GOOS == "darwin"`, else `runtime.GOOS`. Stub `windows.go` (no tag; the suffix is the constraint): same behavior, `osName = "windows"`, with a `// Task 5` placeholder comment removed when Task 5 lands.
- [ ] **Step 4: Implement `app.go`.** Mirror `rust/src/app.rs` `run` and `lookup_address`: Mock → success with accuracy, no reverse geocode; At → reverse geocode, no accuracy line, warning when nil; Current → `GetLocation(ctx)` with `context.WithTimeout(context.Background(), timeout)`, then reverse geocode; Address → `Geocode`, where `ErrPlatformUnsupported` gets the *address* message and a nil result gets `address_not_found`. A `ReverseGeocode` error is treated as no address. Runtime-error stdout is `output.JSONError(model.JSONKey(err))` only with `--json`.
- [ ] **Step 5: Implement `main.go`.** `cli.Parse(os.Args[1:])`; on `*UsageError` print `whereami: <msg>\nRun 'whereami --help' for usage.\n` to stderr, exit 2; ModeHelp → `cli.Usage()` to stdout, exit 0; ModeVersion → `platform.Version + "\n"`, exit 0; else `app.Run(req, platform.Native(), app.Timeout)`, write Stdout then Stderr, `os.Exit(Code)`.
- [ ] **Step 6: Run `go test ./...` and `go vet ./...`; also `GOOS=linux go vet ./...` and `GOOS=darwin go vet ./...`.** Expected: PASS everywhere (proves the other OSes build).
- [ ] **Step 7: Add the port to `conformance/ports.json`** exactly as in the design (`"go"` entry, `path` `go/out/whereami`, `build` `go build -C go -o out/whereami.exe .`, `completions: false`, `linux` entry with `go build -C go -o out/whereami .`).
- [ ] **Step 8: Build and run conformance.** `go build -C go -o out/whereami.exe .` then `pwsh conformance/run.ps1 -Port go`. Expected: every case PASS (29 pass, 0 fail, 0 skipped, as the other ports report), including `version` → `whereami 0.4.0 (windows)`.
- [ ] **Step 9: Run the runner self-test.** `pwsh conformance/run.ps1 -Port go -CasesPath conformance/runner-selftest.json`. Expected: every case FAIL.
- [ ] **Step 10: Commit** `go: platform seam, app, main; passes conformance`, then `git switch main && git merge --no-ff go-m1-scaffold`.

## Milestone 2 — branch `go-m2-windows`

### Task 4: COM layer

**Files:**
- Create: `go/internal/platform/com_windows.go`
- Test: `go/internal/platform/com_windows_test.go`

**Interfaces:**
- Produces (unexported, Windows only):
  - `type comObj struct{ vtbl *[64]uintptr }` — a COM interface pointer is `*comObj` (non-Go memory; keeps `go vet`'s unsafeptr check quiet)
  - `func (o *comObj) call(slot int, args ...uintptr) int32` — `syscall.SyscallN(o.vtbl[slot], uintptr(unsafe.Pointer(o)), args...)`, HRESULT as `int32`
  - `func (o *comObj) release()` (slot 2; nil-safe); `func (o *comObj) queryInterface(iid *windows.GUID) (*comObj, error)` (slot 0)
  - `type hresultError int32` with `Error()` = `HRESULT 0x%08X`
  - `func check(hr int32) error` — `hr < 0` → `hresultError(hr)`, else nil (S_FALSE is success)
  - `func mapHRESULT(err error) error` — `hresultError` 0x80070005 → `ErrPermissionDenied`, 0x800705B4 → `ErrTimeout`, other `hresultError` → `ErrLocationUnavailable`; model sentinels pass through unchanged
  - `func awaitAsync(ctx context.Context, op *comObj) error` — QI for `IAsyncInfo` (`00000036-0000-0000-C000-000000000046`), poll `get_Status` (slot 7) every 50 ms: 1 Completed → nil; 2 Canceled → `ErrTimeout`; 3 Error → read `get_ErrorCode` (slot 8) and return `hresultError(code)`; on `ctx.Done()` call `Cancel` (slot 9) and return `ErrTimeout`. Releases the `IAsyncInfo`.
  - combase procs via `windows.NewLazySystemDLL("combase.dll")`: `RoInitialize`, `RoUninitialize`, `RoGetActivationFactory`, `RoActivateInstance`, `WindowsCreateString`, `WindowsDeleteString`; small Go wrappers returning `error` via `check`.
  - GUIDs via `windows.GUIDFromString("{…}")`.

- [ ] **Step 1: `git switch -c go-m2-windows`; `go get golang.org/x/sys/windows@latest`.**
- [ ] **Step 2: Write the failing tests** (`com_windows_test.go`).
  - `TestMapHRESULT`: 0x80070005 → `ErrPermissionDenied`; 0x800705B4 → `ErrTimeout`; 0x80004005 → `ErrLocationUnavailable`; `ErrTimeout` → `ErrTimeout`.
  - `TestCheck`: 0 and 1 → nil; `int32(-2147024891)` → `hresultError`.
  - A fake async operation built with `syscall.NewCallback`: a `[64]uintptr` vtable whose slot 0 (QI) writes the object itself and returns 0, slot 2 returns 0, slot 7 writes a status from a test-controlled sequence, slot 8 writes a test-controlled error code, slot 9 records a cancel. Tests: `TestAwaitAsyncCompleted` (Started, Started, Completed → nil); `TestAwaitAsyncErrorCodeMapped` (Error with code 0x800705B4 → `mapHRESULT` gives `ErrTimeout`); `TestAwaitAsyncCanceled` (Canceled → `ErrTimeout`); `TestAwaitAsyncDeadline` (always Started, ctx 120 ms → `ErrTimeout` and Cancel recorded).
- [ ] **Step 3: Run `go test ./internal/platform/`.** Expected: FAIL (undefined).
- [ ] **Step 4: Implement `com_windows.go`.** Comments explain the COM layout once (slots 0–2 IUnknown, 3–5 IInspectable, own methods from 6), as `Com.java` does.
- [ ] **Step 5: Run `go test ./...` and `go vet ./...`.** Expected: PASS.
- [ ] **Step 6: Commit** `go: by-hand COM helpers for WinRT`.

### Task 5: Windows backend and live check

**Files:**
- Modify: `go/internal/platform/windows.go` (replace the stub)

**Interfaces:**
- Consumes: Task 4's helpers, `Bounded`.
- Produces: `windowsPlatform` satisfying `Platform`; `native()` returns it.

Constants (from `WindowsPlatform.java`, accuracy corrected): class `Windows.Devices.Geolocation.Geolocator`; IIDs `IGeolocatorStatics 9A8E7571-2DF5-4591-9F87-EB5FD894E9B7`, `IGeolocator A9C3BF62-4524-4989-8AA9-DE019D2E551F`, `IAsyncOperation<GeolocationAccessStatus> DE2B24D0-B726-57B1-A7C5-E5A13932B7DE`, `IAsyncOperation<Geoposition> EE73ECF0-099D-57E5-8407-5B32E5AF1CC4`; slots: statics `RequestAccessAsync` 6, geolocator `put_DesiredAccuracy` 7, `GetGeopositionAsyncWithAgeAndTimeout` 14, async op `GetResults` 8, geoposition `get_Coordinate` 6, geocoordinate `get_Latitude` 6, `get_Longitude` 7, `get_Accuracy` 9; `AccessStatus.Allowed` = 1; **`PositionAccuracy.High` = 1**.

- [ ] **Step 1: Implement `GetLocation(ctx)`.** `Bounded(ctx, func…)`; inside: `runtime.LockOSThread()` (deferred unlock), `RoInitialize(1)` (S_OK/S_FALSE → `defer RoUninitialize`; `RPC_E_CHANGED_MODE` 0x80010106 → continue without uninit; else `ErrLocationUnavailable`), then the four steps of `WindowsPlatform.query` in order with `awaitAsync(ctx, …)`, the timeout argument as the time left until `ctx`'s deadline in 100 ns ticks, every acquired pointer `defer`-released, the HSTRING deleted. Return `mapHRESULT(err)`. `ReverseGeocode` → `nil, nil`; `Geocode` → `ErrPlatformUnsupported`. Comments point at `windows.zig` and `WindowsPlatform.java` and note the `High` correction.
- [ ] **Step 2: Run `go test ./...`, `go vet ./...`, and `GOOS=linux go vet ./...`.** Expected: PASS.
- [ ] **Step 3: Build and run conformance.** `go build -C go -o out/whereami.exe .`; `pwsh conformance/run.ps1 -Port go`. Expected: all PASS.
- [ ] **Step 4: Live run.** `go/out/whereami.exe` and `go/out/whereami.exe --json`. Expected with location allowed: `Location: …` / `Accuracy: …m`, exit 0, nothing on stderr, position matching the Rust port's (`rust/target/release/whereami.exe --json`).
- [ ] **Step 5: Ask the owner to turn off *Let desktop apps access your location*,** run `go/out/whereami.exe --json`, and confirm `{"error":"permission_denied"}` + `Error: location permission denied.`, exit 1; then turn it back on. Record both checks as a dated note in `PROGRESS.md`.
- [ ] **Step 6: Commit** `go: Windows backend over WinRT (by-hand COM)`, then merge `go-m2-windows` into `main` with `--no-ff`.

## Milestone 3 — branch `go-m3-docs`

### Task 6: Anatomy, comparison, progress

**Files:**
- Create: `go/README.md`
- Modify: `docs/comparison.md`, `PROGRESS.md`, `README.md`

- [ ] **Step 1: `git switch -c go-m3-docs`. Write `go/README.md`** in the shape of `rust/README.md`: what it is, build/run/test commands, then **Anatomy** in reading order: `go.mod`; `main.go`; `model`; `output`; `cli` (pflag, why not stdlib `flag`: `Paris --json`); `app` (fakes, `Outcome`); `platform.go` + build constraints (file suffix vs `//go:build`, how Linux/macOS slot in); `Bounded` (goroutine + channel + `select`/`ctx.Done()`); `com_windows.go` (vtables by hand, `SyscallN`, `NewCallback` fakes in tests); `windows.go` (the four steps; the `PositionAccuracy.High` = 1 note). Each section links the file.
- [ ] **Step 2: Add a Go column to every row of `docs/comparison.md`**, matching the other columns' style; Linux binding cell: "not yet (planned: `godbus/dbus`)".
- [ ] **Step 3: Add the `go` row to `PROGRESS.md`** (scaffold ✅, conformance ✅, Windows live ✅, Linux ⬜, macOS ⬜, Anatomy ✅); update the root `README.md` intro list and layout table to include `go/` and the "Checking a port" example list if it names ports.
- [ ] **Step 4: Verify links.** Every relative link added in Steps 1–3 resolves to an existing file (check by listing each target).
- [ ] **Step 5: Commit** `go: Anatomy walkthrough, comparison column, progress`, then merge into `main` with `--no-ff`.
