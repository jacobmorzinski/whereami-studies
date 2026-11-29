# Go Linux GeoClue Backend Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `whereami` (Go) on Linux returns the GeoClue2 position over the system D-Bus. It uses the same error mapping, 250 ms best-fix window and 10 s bound as the other ports.

**Architecture:** `native_linux.go` implements `platform.Platform` with `github.com/godbus/dbus/v5`, and the request's `context.Context` bounds every call and wait directly, with no `Bounded`. Pure helpers live in `geoclue_linux.go` and are unit-tested without a bus: error mapping, signal filtering and best-fix selection. `native_other.go` stops claiming Linux.

**Tech Stack:** Go 1.25 (`go.mod`), toolchain go1.26 locally, godbus/dbus v5.2.2, existing pflag and x/sys.

**Spec:** `docs/superpowers/specs/2026-11-29-go-linux-geoclue-design.md`

**Branch:** create `go-m4-linux` from `main`. The spec is already on `main`, and Task 1 commits this plan.

## Global Constraints

- `go.mod` keeps `go 1.25.0`. Add `github.com/godbus/dbus/v5 v5.2.2`, whose own `go.mod` says `go 1.20` and needs x/sys v0.27, so MVS keeps x/sys v0.47.0. After `go get`, check `head -3 go/go.mod` still says `go 1.25.0` with no `toolchain` line.
- godbus is imported only from `*_linux.go` files. Windows files are untouched and Windows behavior doesn't change.
- D-Bus names:
  - service `org.freedesktop.GeoClue2`
  - manager path `/org/freedesktop/GeoClue2/Manager`
  - interfaces `org.freedesktop.GeoClue2.Manager`, `.Client`, `.Location`
  - signal `org.freedesktop.GeoClue2.Client.LocationUpdated` with args `(old, new ObjectPath)`
- `DesktopId` = `"whereami"`. `RequestedAccuracyLevel` = `uint32(8)`; it must be a `u` variant, not an int.
- Best-fix window `250 * time.Millisecond`, deadline margin `50 * time.Millisecond`. The smallest `Accuracy` wins, and on a tie the earlier fix.
- Errors are only the existing `model` sentinels (wrapping with `%w` is allowed). Any error name containing `AccessDenied` → `ErrPermissionDenied`. A context done/expired → `ErrTimeout`. Everything else → `ErrLocationUnavailable`. Nothing panics.
- Use a private connection: `dbus.ConnectSystemBus()`, closed with `defer conn.Close()`. Don't use the shared `dbus.SystemBus()`.
- Reverse geocode → `nil, nil`. Geocode → `nil, model.ErrPlatformUnsupported`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` (or the implementing model's own name).

## Review Focus

1. **Signal race:** a `LocationUpdated` sent before we subscribe is lost and the run times out. `AddMatchSignalContext` and `conn.Signal(ch)` must come before the `Start` call. The reviewer checks the order in `native_linux.go`.
2. **Other traffic on the signal channel:** godbus delivers *every* signal on the connection to `ch`, including `org.freedesktop.DBus.NameAcquired` and other clients' `LocationUpdated`. Only our client's `LocationUpdated` counts. This is pinned by the `locationPath` tests in Task 1.
3. **Deadline during a D-Bus call** (GeoClue slow to activate, a call that hangs): the result must be `timeout`, not `location_unavailable`. This is pinned by `TestMapErrContextIsTimeout` in Task 1.
4. **`Stop` after the deadline:** sending `Stop` with the already-expired request context would fail at once and never reach GeoClue. `Stop` uses a fresh `context.WithTimeout(context.Background(), 500*time.Millisecond)`. The reviewer checks this.
5. **No system bus / GeoClue missing** (`ServiceUnknown`): a fast `location_unavailable`, only the spec's stderr, and no panic. This is pinned by the `mapErr` tests (Task 1) and the bus probe (Task 2 Step 5).

---

### Task 1: Pure GeoClue helpers

**Files:**
- Create: `go/internal/platform/geoclue_linux.go`
- Create: `go/internal/platform/geoclue_linux_test.go`
- Modify: `go/go.mod`, `go/go.sum` (`go get github.com/godbus/dbus/v5@v5.2.2`, run in `go/`)
- Commit also: `docs/superpowers/plans/2026-11-29-go-linux-geoclue.md`

**Interfaces:**
- Produces (package `platform`, Linux only):
  - `const geoclueService, managerPath, managerIface, clientIface, locationIface` (the names from Global Constraints), `desktopID = "whereami"`, `accuracyExact uint32 = 8`, `bestFixWindow = 250 * time.Millisecond`, `deadlineMargin = 50 * time.Millisecond`
  - `func mapErrName(name string) error`: `ErrPermissionDenied` if `strings.Contains(name, "AccessDenied")`, otherwise `ErrLocationUnavailable`
  - `func mapErr(err error) error`: nil → nil. `errors.Is(err, context.DeadlineExceeded)` or `context.Canceled` → `ErrTimeout`. `errors.As` to `dbus.Error` (check `*dbus.Error` too, since godbus returns the value type from calls) → `mapErrName(e.Name)`. Anything else → `ErrLocationUnavailable`. A non-nil result wraps the sentinel with the original error text (`fmt.Errorf("%w (%v)", sentinel, err)`).
  - `func locationPath(sig *dbus.Signal, client dbus.ObjectPath) (dbus.ObjectPath, bool)`: true only when `sig.Path == client`, `sig.Name == clientIface+".LocationUpdated"`, and `sig.Body` has 2 elements of which `Body[1]` is a `dbus.ObjectPath`. It returns `Body[1]`.
  - `func bestFix(ctx context.Context, fixes <-chan model.Location, grace time.Duration) (model.Location, error)`: waits for the first fix, or returns `ErrTimeout` when `ctx` is done. Once there is a fix, it keeps reading until `first+grace` or `deadline-deadlineMargin`, whichever is earlier (the `deadline` comes from `ctx.Deadline()`; no deadline → only the grace applies). It returns the smallest accuracy; on a tie it keeps the earlier fix. A closed channel ends the wait: it returns the best so far, or `ErrLocationUnavailable` if there was none.

- [ ] **Step 1: Write the failing tests** in `geoclue_linux_test.go` (package `platform`). `fix(a float64)` means `model.Location{Latitude: 1, Longitude: 2, Accuracy: a}`:
  - `TestMapErrName`, table: `"org.freedesktop.DBus.Error.AccessDenied"` → `ErrPermissionDenied`; `"org.freedesktop.DBus.Error.ServiceUnknown"`, `"org.freedesktop.DBus.Error.Failed"` and `""` → `ErrLocationUnavailable` (`errors.Is`).
  - `TestMapErrDBusError`: `mapErr(dbus.Error{Name: "org.freedesktop.DBus.Error.AccessDenied"})` is `ErrPermissionDenied`; the same with `&dbus.Error{…}`; `ServiceUnknown` → `ErrLocationUnavailable`.
  - `TestMapErrContextIsTimeout`: `mapErr(fmt.Errorf("call: %w", context.DeadlineExceeded))` and `mapErr(context.Canceled)` → `ErrTimeout`.
  - `TestMapErrOther`: `mapErr(errors.New("dial unix /x: connect: no such file"))` → `ErrLocationUnavailable`; `mapErr(nil) == nil`.
  - `TestLocationPath`, with `client := dbus.ObjectPath("/org/freedesktop/GeoClue2/Client/1")`:
    - `&dbus.Signal{Path: client, Name: clientIface+".LocationUpdated", Body: []any{dbus.ObjectPath("/"), dbus.ObjectPath("/L/2")}}` → `"/L/2", true`
    - the same signal with path `/org/freedesktop/GeoClue2/Client/9` → false
    - `Name: "org.freedesktop.DBus.NameAcquired"` → false
    - a body of 1 element → false
    - a `Body[1]` that is a `string` → false
  - `TestBestFixPrefersFineAfterCoarse`: buffered channel with `fix(25000)` then `fix(10)`, `grace` 20 ms, `ctx` 5 s → `fix(10)`.
  - `TestBestFixTieKeepsFirst`: `{1,1,10}` then `{2,2,10}` → `{1,1,10}`.
  - `TestBestFixSingleFixReturnsAfterGrace`: one `fix(5)`, `grace` 50 ms → `fix(5)`; elapsed ≥ 45 ms and < 1 s.
  - `TestBestFixIgnoresFixAfterWindow`: `fix(100)` is sent at once, `fix(1)` from a goroutine after 150 ms, `grace` 50 ms → `fix(100)`.
  - `TestBestFixClampsGraceToDeadline`: one `fix(5)`, `grace` 250 ms, `ctx` timeout 80 ms → `fix(5)` with elapsed < 150 ms.
  - `TestBestFixTimeoutWithoutFix`: empty open channel, `ctx` 50 ms → `ErrTimeout`; elapsed ≥ 40 ms and < 500 ms.
  - `TestBestFixClosedWithoutFix`: closed empty channel → `ErrLocationUnavailable`, returned at once.
- [ ] **Step 2: Run** `go test -C go ./internal/platform/` → build failure (undefined `mapErr`, etc.).
- [ ] **Step 3: Implement** `geoclue_linux.go` to the Interfaces block above. Add the godbus dependency with `cd go && go get github.com/godbus/dbus/v5@v5.2.2`, then check the `go.mod` constraint from Global Constraints. Give the file a short doc comment saying it holds the bus-free parts of the Linux backend.
- [ ] **Step 4: Run** `go test -C go ./...` → all pass, and `go vet -C go ./...` → no output.
- [ ] **Step 5: Commit** `go/` and the plan with the message `go: GeoClue helpers for the Linux backend (godbus)`.

### Task 2: `native_linux.go` backend

**Files:**
- Create: `go/internal/platform/native_linux.go`
- Modify: `go/internal/platform/native_other.go`. Its build line becomes `//go:build !linux && (!windows || !(amd64 || arm64))`, and its comment no longer says Linux needs a backend; macOS and 32-bit Windows are still listed.

**Interfaces:**
- Consumes: everything in Task 1's Produces block.
- Produces: `const osName = "linux"`, `type linuxPlatform struct{}` implementing `Platform`, and `func native() Platform { return linuxPlatform{} }`.

- [ ] **Step 1: Implement `linuxPlatform.GetLocation(ctx)`**. It follows the order in the spec's Decisions, and every call uses `CallWithContext(ctx, …)`:
  1. `dbus.ConnectSystemBus()`, then `defer conn.Close()`.
  2. `Manager.CreateClient` → `client dbus.ObjectPath`.
  3. Set the properties through `org.freedesktop.DBus.Properties.Set` (`clientIface`, `"DesktopId"`, `dbus.MakeVariant(desktopID)`), then `"RequestedAccuracyLevel"`, `dbus.MakeVariant(accuracyExact)`.
  4. `conn.AddMatchSignalContext(ctx, dbus.WithMatchObjectPath(client), dbus.WithMatchInterface(clientIface), dbus.WithMatchMember("LocationUpdated"))`, then `sigs := make(chan *dbus.Signal, 16)` and `conn.Signal(sigs)`.
  5. `Client.Start`. From here on, `defer` a `Client.Stop` call on a fresh 500 ms context (Review Focus 4), ignoring its error.
  6. A goroutine reads `sigs`. Each `locationPath` hit has `Latitude`, `Longitude` and `Accuracy` read via `Properties.Get` (`locationIface`) with `ctx`. A failed or non-`float64` read skips that update. Good fixes go into a `fixes` channel. The goroutine ends on `ctx.Done()` or a closed `sigs`.
  7. `return bestFix(ctx, fixes, bestFixWindow)`.

  Every error goes through `mapErr`. `ReverseGeocode` returns `nil, nil` and `Geocode` returns `nil, model.ErrPlatformUnsupported`. Give the file a doc comment in the style of `native_windows.go`: it follows `rust/src/platform/linux.rs` and `original/whereami/src/platform/linux.zig`, the `_linux` suffix is its build constraint, and it uses ctx directly instead of `Bounded` because godbus takes contexts.
- [ ] **Step 2: Build and test.** `go build -C go -o out/whereami .`, `go test -C go ./...` and `go vet -C go ./...` → all clean. `GOOS=windows GOARCH=amd64 go vet -C go ./...` → clean (a short-term cross-check). `GOOS=darwin go vet -C go ./...` → clean (proves `native_other.go` still covers macOS).
- [ ] **Step 3: Conformance.** `bash conformance/run.sh --port go` → `29 passed, 0 failed, 0 skipped`.
- [ ] **Step 4: Live smoke** (location services on, desktop file installed). `go/out/whereami` → `Location: 42.3958, -71.1473` / `Accuracy: 10m`, exit 0. `go/out/whereami --json` → `{"latitude":42.3958,"longitude":-71.1473,"accuracy":10,"address":null}`, exit 0, empty stderr. Paste both outputs with `time` wall times.
- [ ] **Step 5: Bus probes.**
  - `DBUS_SYSTEM_BUS_ADDRESS=unix:path=/nonexistent go/out/whereami --json; echo $?` → `{"error":"location_unavailable"}`, exit 1, well under 1 s, with only the spec's stderr line (`Error: …`).
  - The same with `unix:path=garbage:` → `location_unavailable`, no panic.
  - `--version` → `whereami 0.4.0 (linux)`.

  Paste the outputs.
- [ ] **Step 6: Commit** `go/` with the message `go: Linux backend over GeoClue2 (godbus)`.

### Task 3: Docs and progress

**Files:**
- Modify: `go/README.md`:
  - line 10: the Linux row becomes ✅ GeoClue2 over D-Bus via godbus/dbus
  - lines 24–26: Linux build/run/test commands and the desktop-file install line `cp assets/whereami.desktop ~/.local/share/applications/`
  - the `go.mod` dependency list gets godbus
  - the platform section around line 148: `native_linux.go`, `geoclue_linux.go`, the new `native_other.go` constraint
  - a new Anatomy step for the Linux files (godbus `Object.Call`, `dbus.Variant`, the signal channel and why it needs filtering, ctx in place of `Bounded`, and a `select` on two channels)
  - lines 211+: remove Linux from "What Linux and macOS will need"
- Modify: `docs/comparison.md`, Go cells of row 12 (per-OS selection: add `native_linux.go`, and the new `native_other.go` line) and row 14 (Linux binding: godbus v5.2, plain `Object.Call` on method names with no proxies, signals on a Go channel filtered by path and name, errors mapped by `dbus.Error.Name`, ctx-bounded calls).
- Modify: `PROGRESS.md`. Only after the user's live checks, set the go Linux cell to ✅ and add a dated `2026-11-29 go, Linux live` note in the style of the existing ones (location on, location off, desktop file removed, timings, tests and conformance counts).

- [ ] **Step 1: Edit the README and comparison** as listed. Every code identifier named must exist in the code (`grep` each one).
- [ ] **Step 2: Hand the user the three live checks** (location on; `gsettings set org.gnome.system.location enabled false` → expect `permission_denied`, exit 1, then turn it back on; desktop file moved away → record what happens, then restore it) and wait for their results.
- [ ] **Step 3: Update PROGRESS** with the user's results, verbatim numbers.
- [ ] **Step 4: Commit** `go/README.md`, `docs/comparison.md` and `PROGRESS.md` with the message `go: document the Linux backend; progress`.
