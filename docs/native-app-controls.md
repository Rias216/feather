# Native application controls

Feather's APP tab uses Windows UI Automation patterns and explicit Win32 input.
Agents use the bundled CLI or authenticated loopback JSON API. Control actions
do not use image recognition, global mouse/keyboard injection, or PowerShell.

Each app has a resident MTA control worker. Inspection caches properties, bounds
the traversal, returns supported patterns, and provides opaque references for
virtual controls. Names must match exactly and ambiguous names are rejected.
References expire when providers replace controls or workers restart. A failed
write is never automatically replayed against another connection or old pixels.

The APP tab has Launch/Attach and searchable Read/Invoke/Set controls. Native
controls work when an application's preview is unavailable. The frontend queues
input in order and waits for acknowledgements. Backend queues separate apps,
input, capture, and scripting. Queued native actions honor caller deadlines.

Capture uses a separate disposable process: PrintWindow can block indefinitely
inside an application's renderer, so it must not run inside the harness or its
UIA worker. Capture has a two-second deadline, clips to the client area, preserves
native window sizes, and returns only metadata when pixels are unchanged.

Targeted text replaces and verifies the value. RichEdit verification can read
WM_GETTEXT after a provider reports a differing paragraph terminator; it does not
send the write again. Untargeted text and plain keys report queued input, which
requires checking resulting application state. Modified shortcuts resolve to
classic native menu commands; unsupported shortcuts return an error.

Text is written once, then read-back is polled for up to 1.5 seconds to accommodate
asynchronous providers such as Electron. Missing cached properties use safe
defaults; disappearing controls return a partial inspection with `incomplete`
and `warnings`. The sidebar preserves the partial tree and identifies the limit.
Rejected advertised actions produce a descriptive error without replaying them.

Chrome, Chromium, Edge, Brave and VS Code launch with
`--disable-backgrounding-occluded-windows` and `--force-renderer-accessibility`,
preserving caller-supplied options. The rendering option prevents Chromium from
backgrounding occluded windows ([Chromium switch definition](https://chromium.googlesource.com/chromium/src/+/master/content/public/common/content_switches.cc)).
This applies to newly started processes. Attached or reused browser processes
keep their original command line; use a separate `--user-data-dir` when an
existing browser does not paint offscreen.

Native enumeration reuses a single Windows callback rather than allocating
permanent callbacks on every launch poll. Docking requires positive dimensions:
`feather app dock true WIDTH HEIGHT [X Y]`; `dock false` restores the window.

Attached applications survive session cleanup with their position and styles
restored. Explicit close sends WM_CLOSE to an attached app without force-killing
it. Detach restores the window and releases it without closing it. Session
cleanup closes applications launched by that session.

## Build and run

```powershell
./scripts/build-native.ps1
go build -o bin/feather.exe ./cmd/feather
./bin/feather.exe --gui
```

`run.bat` builds the companion too. Ship the versioned native executable and
`feather-native.json` beside Feather. The manifest permits rebuilding while old
workers are running. `FEATHER_NATIVE_HOST` can identify a worker executable or
directory for development. No compilation happens during automation.

```powershell
$env:FEATHER_NATIVE_HOST = (Resolve-Path bin).Path
$env:FEATHER_SMOKE = '1'
$env:FEATHER_COMPAT_SMOKE = '1'
$env:FEATHER_ELECTRON_SMOKE = '1'
go test ./internal/apphost -count=1 -timeout 90s
./scripts/test-native.ps1
go test ./...
go test -race ./internal/apphost ./internal/gui ./internal/core -run 'Test(CLIWrite|ManagersDoNot|QueuedNative|DuplicateNames|Frame|InstancesStay|RegistryCallback|App)'
```

## Verification on this machine

On October 5, 2026, live APP-tab checks covered Notepad, Calculator and Character
Map, with a read-only probe of Discord's Electron provider. Notepad exposed 26
controls and verified Unicode text; Calculator exposed 45 controls and native
button invocation changed its display. Calculator launches measured around
0.38 seconds on this machine. Character Map exercised toggling and RichEdit text.
Captured previews were visually inspected. Regression checks cover stale refs,
foreign HWND rejection, duplicate names, deadlines, focus without invocation,
Save As modal controls, attached-window restoration and duplicate-write prevention.

Additional live checks covered Chrome, Paint, Explorer, 7-Zip and VS Code.
After these improvements, Explorer completed a 1,200-node-budget inspection
with 279 returned controls, VS Code Set/Read verified its asynchronous picker
text, and Chrome exposed page inputs and rendered the fixture body offscreen.
The Chrome regression checks accessibility, Unicode Set/Read and body pixels;
managed tests check delayed read-back, bounded verification and one write only.

Accessibility coverage depends on the application. Discord's running provider
exposed only a shallow tree in this session. Custom canvases, unavailable
providers, elevated apps and controls without usable patterns may require the
application's own API, CLI, or scripting bridge. A native API cannot invent
controls the application does not expose.

## Antivirus findings

Local Defender events recorded `Trojan:Win32/Bearfoos.A!ml` against earlier
Feather and temporary Go executables at 13:20–13:22 on October 5. The events
identify the files and classification, not the underlying reason for detection.
The rewrite removes runtime source compilation and automation PowerShell, plus
execution-policy bypass from explicit scripting. The selected Wails build uses
its default Go WebView2 loader; its optional in-memory DLL loader is not linked.

An attempted custom Defender scan reported that both new binaries were skipped,
so that attempt does **not** establish that they are clean or resolve the alert.
No exclusions or antivirus settings were changed. Consistent code signing and
submission of the exact flagged artifact for vendor analysis remain legitimate
release steps. See Microsoft's [software developer FAQ](https://learn.microsoft.com/en-us/defender-xdr/developer-faq).
