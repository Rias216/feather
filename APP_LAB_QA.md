# App Lab desktop QA

Date: 2026-11-02. Source: current Windows worktree based on `b52f532`.
Tools: Go 1.26.5 (windows/amd64), Node 24.11.1, .NET Framework C# compiler,
and the installed Chromium browser. Native helpers and the audit CLI were rebuilt
from the current source. All live fixtures ran in owned private desktops with
temporary profiles and session storage.

## Result

The final `go test -race ./... -count=1 -json -timeout=10m` run passed with
integration and performance enabled: **59 Go test/fuzz entries, 0 failures and
0 skipped tests**, including **20 live Windows integration tests**. The GUI test
runs **15 passing Node frontend regressions**. The apphost package took 118.3s.

Both final fuzz campaigns passed: **241,110** validation inputs and **271,554**
JSON inputs (**512,664 total**), with no crash or failing corpus saved.
`go vet ./...` and `git diff --check` passed. Earlier ordinary `go test ./... -count=1`
also passed; the final race run additionally exercised the live scenarios.

Evidence is saved under `bin/app-lab-audit/`: `final-tests.jsonl`,
`fuzz-validation.log`, `fuzz-json.log`, `performance.json`, `performance.log`,
and screenshots (`viewer.png`, `standalone.png`, `chromium.png`,
`saved-desktop.png`, `desktop-save-dialog.png`). Earlier failure/reproduction logs
are retained separately; `final-tests.jsonl` is the authoritative final suite.

## Coverage and evidence

| Area | Verified cases | Evidence |
| --- | --- | --- |
| Normal native flows | Launch, discovery, fill/read/invoke/expect, focused typing, shortcuts, mouse strokes, graceful and forced close, CLI and MCP image responses | `integration_windows_test.go`, `adversarial_windows_test.go` |
| Text and selectors | Empty clears, Unicode, multiline text, 20,000-character input, read-only controls, disabled and duplicate controls, root selectors, stale refs, replacement windows and automation-worker recovery | `integration_windows_test.go`, `adversarial_windows_test.go`, `snapshot_test.go` |
| Invalid input | Missing/empty/malformed targets, NUL text, unsupported chords, NaN/infinite/negative coordinates, scroll bounds, malformed JSON, scalar nulls, null array items and nested flows | `input_validation_test.go`, `request_json_test.go`, `cli_validation_test.go`, `transport_test.go` |
| Boundaries | Flows with 0/1/32/33 steps, strokes with 0/1/2/256/257 points, 64–4096 app sizes and 640×480–4096×4096 desktops, actual capture dimensions, file transfers at 0/128 MiB/128 MiB+1 | `input_validation_test.go`, `resize_windows_test.go`, `transfer_test.go` |
| Desktop layout | Drag, minimize/restore, shrinking a desktop with normal, maximized, minimized and modal windows, restore from the desktop taskbar | `integration_windows_test.go`, `edge_cases_windows_test.go` |
| Persistence | Restart/resume, retained profiles and shared files, explicitly stopped apps, rename/delete, live-session locking, concurrent launch reservations, 64-app metadata, large/trailing/oversized manifests, failed autosave and recovery | `sessions_test.go`, `integration_windows_test.go`, `isolation_recovery_windows_test.go` |
| Error handling | Failed later flow retains the first write and skips remaining steps, no action replay, shell nonzero exit and cancellation, short writes/read errors, bad image decode, partial restore errors, input timeout and late responses | `edge_cases_windows_test.go`, `adversarial_windows_test.go`, `transfer_test.go`, frontend/browser tests |
| Security boundaries | Owner replacement during authentication, concurrent token revocation, cross-owner access/close attempts, origin/Host rejection, missing/wrong credentials, redirect refusal, environment credential filtering, traversal/ADS/device paths, junction escape and overwrite refusal | `owner_test.go`, `transport_test.go`, `adversarial_windows_test.go`, `cli_validation_test.go` |
| Viewer UI | Production JS/CSS in a real Chromium window: narrow sidebar, fit/zoom/pan space, pause/resume, paused resolution change, text delivery, decode recovery and preservation of the agent's selected target | `viewer_windows_test.go`, `testdata/viewer_browser.js`; saved `viewer.png` visually inspected |
| Frontend events | 15 Node regressions: session pinning/reset/errors, stale patch/decode rejection, surface changes, coalesced resize/input, pointer cancellation, Unicode paste, IME deduplication, shortcuts/F6, timeout without replay | `internal/gui/testdata/app_lab_runtime.cjs` |
| Pixels and performance | Pixel-for-pixel RGB/opacity checks for full/cropped/1-pixel PNGs; real animation capture for native apps and Chromium, standalone and shared desktops, at 800/1600 output widths | `png_windows_test.go`, `performance_windows_test.go`; `performance.json` |

Test file names above are relative to `internal/apphost` unless otherwise noted.

## Fixes in the worktree

- **Malformed selectors could become focused input.** An empty `id:` or zero
  `hwnd:` lost its target and could type into the focused control. Parsing now
  preserves explicit target intent and validates malformed/empty selectors before
  direct input or any flow step. Legitimate untargeted typing still works.
- **JSON null could become destructive default input.** Go previously decoded
  null text, coordinates and window guards as empty/zero values. Request decoding
  now rejects null scalars and null collection items, preserves intentional empty
  strings/zero coordinates and CLI defaults, and rejects nested flows before
  recursively decoding them.
- **Desktop shrink could strand windows offscreen.** Resolution changes now fit
  owned visible windows into the workspace. Minimized windows stay minimized;
  the shell fits their cached application geometry after restore, including
  restore from its taskbar. The first native restore-bounds approach failed the
  WinForms regression and was replaced with the verified shell handling.
- **Native control and discovery errors.** WinForms control classes are
  recognized; read-only edits are labelled and protected; root selectors work;
  duplicate traversal of the same modal control is deduplicated; overview includes
  multiline inputs and checkboxes; compact selectors account for case-insensitive
  ID/name collisions and empty observed values.
- **Unsafe or inconsistent input handling.** Flow preflight rejects malformed
  later steps before the first mutation. Fill requires a target, malformed
  CLI flags fail before delivery, punctuation cannot become unrelated Windows
  virtual keys, and horizontal step-wheel direction matches native wheel units.
- **Owner and connection races.** Requests retain the authenticated owner object
  through nested operations; owner registration/revocation is serialized; the CLI
  requires explicit selection when its inherited connection is unavailable.
  Empty app lists serialize as arrays.
- **Persistence and recovery errors.** Concurrent launches reserve capacity and
  manifest space together; reader/writer limits agree; incomplete package staging
  is never published; session stop waits for its specific teardown; autosave
  failures remain visible and retry without losing pending metadata.
- **Viewer state bugs.** Paused/connecting desktop resolution changes work,
  restored tab selection survives metadata delay, workspace switches clear stale
  session/deletion state, surface changes cancel old pointer input even with
  identical encoded pixels, and resize layout work is deferred/coalesced.
- **Native rendering.** Taskbar captions render at the correct translated
  position. PNG encoding operates on opaque RGB with validated cropped regions;
  capture timing separates rendering, resizing, comparison and encoding.

An early CLI wait failure in this audit used an old executable because the first
build wrapper exited before rebuilding it. Rebuilding the CLI corrected that
audit setup error; the complete CLI launch/wait/flow/close test runs against the
fresh binary in the final suite.

## Performance

Separate measurements from the current native helper, with changed pixels
counted rather than requests alone:

| Capture case | Changed FPS | Median request ms | P95 request ms |
| --- | ---: | ---: | ---: |
| Native app, width 800 | 23.5 | 41.1 | 54.2 |
| Native app, width 1600 | 22.8 | 41.9 | 54.2 |
| Desktop, width 800 | 24.0 | 40.7 | 53.0 |
| Desktop, width 1600 | 17.9 | 54.8 | 66.5 |
| Chromium app, width 800 | 29.3 | 32.3 | 44.6 |
| Chromium desktop, width 800 | 21.8 | 43.8 | 65.5 |

These are short measurements on this machine, not a sustained-load or universal
60 FPS guarantee. Raw measurements and stage timings are in
`bin/app-lab-audit/performance.json`.

## Reproduce

From the repository root in PowerShell:

```powershell
$ErrorActionPreference='Stop'
& .\scripts\build-native.ps1
go build -o bin/feather-audit.exe ./cmd/feather
if ($LASTEXITCODE -ne 0) { throw 'Audit CLI build failed' }
$env:FEATHER_APP_INTEGRATION='1'
$env:FEATHER_APP_PERF='1'
$env:FEATHER_APP_CLI=(Resolve-Path -LiteralPath 'bin/feather-audit.exe').Path
$env:FEATHER_APP_ARTIFACTS=Join-Path (Get-Location).Path 'bin/app-lab-audit'
go test -race ./... -count=1 -timeout=10m
go vet ./...
node --test internal/gui/testdata/app_lab_runtime.cjs
go test ./internal/apphost -run '^$' -fuzz '^FuzzRequestValidation$' -fuzztime=20s -parallel=2
go test ./internal/apphost -run '^$' -fuzz '^FuzzRequestJSON$' -fuzztime=20s -parallel=2
```

## Remaining risks and limits

- Live provider coverage uses WinForms and Chromium fixtures. Accessibility in
  other applications, GPU-only/custom canvas controls, mixed DPI/multiple monitors,
  other Windows versions and prolonged heavy workloads remain unverified.
- The browser integration runs production App Lab JS/CSS with real native backend
  actions through a test bridge. It does not launch the entire Wails host.
- Private desktops separate interaction and profiles; applications retain normal
  user filesystem/network permissions. Chromium/shared desktops use the Windows
  clipboard. This is not a filesystem or network security sandbox.
- Ordinary application minimum/maximum tracking sizes can clamp requested sizes.
  Tests verify and report actual native/capture dimensions instead of assuming a
  requested 4096×4096 app client was accepted.
- Changes are in the worktree. Tests, fixtures and this report should be retained
  together; machine-local binaries, logs and screenshots are under ignored `bin/`.
