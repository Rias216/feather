# Native application controls

Feather's App Lab tab uses Windows UI Automation patterns and explicit Win32 input.
Agents use [MCP](app-lab-mcp.md), the bundled CLI or the authenticated loopback JSON API. Control actions
do not use image recognition, global mouse/keyboard injection, or PowerShell.

Each app has a resident MTA control worker. Inspection caches properties, bounds
the traversal, returns supported patterns, and provides opaque references for
virtual controls. Names must match exactly and ambiguous names are rejected.
References expire when providers replace controls or workers restart. A failed
write is never automatically replayed against another connection or old pixels.

App Lab is a read-only live viewer. Agents launch and control isolated apps
through their API, even when an application's preview is unavailable.
Backend queues separate apps,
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

Chromium browsers, known Electron apps and executables with adjacent
`resources.pak` and `icudtl.dat` launch with
`--disable-backgrounding-occluded-windows` and `--force-renderer-accessibility`,
preserving caller-supplied options. The rendering option prevents Chromium from
backgrounding occluded windows ([Chromium switch definition](https://chromium.googlesource.com/chromium/src/+/master/content/public/common/content_switches.cc)).
Isolated launches receive a unique private `--user-data-dir`; host overrides are
rejected. Host profile overrides are rejected.
Electron's singleton lock uses the user-data directory
([Electron implementation](https://github.com/electron/electron/blob/main/shell/browser/api/electron_api_app.cc)),
so a private Windows desktop alone does not prevent GitHub Desktop from blocking
or handing off to the user's desktop instance. Automatic profiles are removed
after the owned job exits, including on failed launches and session cleanup.
Isolated sign-ins, settings and app files are disposable; export results before
closing. Instances report `temporaryProfile` and their actual `isolation` boundary.
Isolated is the only launch mode, and existing desktop windows cannot be attached.
ValuePattern Set does not necessarily focus an input; target subsequent keys
with its ref so UIA focus precedes posted key input.

Launched applications retain their App Lab ID when an updater or splash window
is replaced. Only windows in the owned job are followed. App Lab is a read-only
live viewer with local preview selection and pause/resume. It never sends app
input; agents handle control, file exchange and lifecycle through their API.
Old controls, marks, cursor and capture workers are cleared on handoff. Capture
reports a window transition instead of disposing the app during the gap.
This lifecycle behavior applies to any executable, independently of Electron
runtime detection. A C++ fixture verifies a destroyed splash, windowless gap,
replacement window and usable controls inside isolation.
The same checks cover child-process handoffs and a `wait` started before the
replacement exists. App Lab clears cached controls, cursor, old preview and
queued input when the HWND/PID changes. Viewport requests carry their expected
`window` HWND; the backend rejects input queued for a replaced window. Delayed
inspection and frame replies from the old window are discarded.

After a Feather restart, `feather app connections` lists saved endpoint paths
without credentials. Explicitly select the intended session using
`feather app --connection FILE list`, then use the same option for app actions.
Inherited guide files can be old; `feather app guide` reads the bundled version.

Native enumeration reuses a single Windows callback rather than allocating
permanent callbacks on every launch poll. Existing desktop windows cannot be
attached, and isolated apps cannot detach or dock onto the host.

## Isolation

`feather app launch PATH [ARGS...]` creates a separate Windows process on a
private desktop with a fresh profile and clean environment. Apps and scripts
have regular Windows file/network permissions. Focus and agent input remain on
the private desktop; the process job owns the new process tree. Chromium apps
share the Windows clipboard for renderer sandbox compatibility; other apps block
host clipboard access. Launch metadata reports `isolation.clipboard`.
Isolated is the only mode. No VM is started.

Agents use `import HOST [APP]`, `files [DIR]` and `export APP HOST` for explicit
copies without overwriting. Data and profiles are deleted on close, so export
work first. `--package DIR` copies adjacent dependencies into a private writable
installation. Existing desktop apps are never adopted. See
[private workspace verification](app-lab-isolation.md).

App Lab shows the agent's app previews and native cursor. Preview selection is
local and pause/resume affects only the picture. There are no manual launch,
file, inspector, input or lifecycle controls. Agent CLI/UIA actions update the
cursor without moving the user's desktop pointer.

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

Live Discord Canary checks after enabling renderer accessibility exposed 246
controls, rendered a 1280×718 preview and verified Quick Switcher input Set/Read,
settings search, dialog dismissal and Friends tab selection. Its updater/main
window handoff preserved the app ID. Custom canvases, unavailable
providers, elevated apps and controls without usable patterns may require the
application's own API, CLI, or scripting bridge. A native API cannot invent
controls the application does not expose.

## App Lab interaction and preview polish

Viewport pointer input now delivers separate press, drag and release messages
to the original child window, preserving gestures across child boundaries.
Adjacent queued drag moves coalesce. Focus loss, tab changes, hidden views and
window handoffs release held buttons. Input and capture use separate ordered
lanes. Precision wheel units preserve fractional trackpad motion, accumulate
queued motion and deliver both axes without turning every event into three
notches. Existing discrete CLI clicks and scroll steps retain their interfaces.

Fit app resizes the actual native client to viewport dimensions and follows
changes while enabled. Resizing preserves the app's private/offscreen position
and avoids window activation. Modal and docked windows reject fitting, and
applications can enforce minimum dimensions. Coordinates and control overlays
use the frame actually painted, including while replacement pixels decode.

Previews follow display density up to 2048 pixels wide, with JPEG quality 82 at
rest. During input, quality 70 and a 1280-pixel limit reduce encode and transfer
work, then the preview refines after 2.5 seconds without input. Coordinates
continue to use native dimensions. Workers reuse outer/client/scaled bitmap
buffers and pixel storage, crop the client with BitBlt, and cache the encoder and
Windows SHA-256 provider. Unchanged revisions omit pixel data and decoding.
Snapshots publish only when capture dimensions change. Active input refreshes
promptly; unchanged idle frames back off to one capture per second. Changing
frames pace to capture cost, and the next capture waits for the previous image
to decode and paint. Input continues independently. The toolbar shows preview
round-trip time, with worker capture time and decode/paint time in its tooltip;
these are stage measurements, not input-to-display latency.

The Go capture path retains the decoded image string directly instead of
serializing and parsing the whole worker reply again. A local conversion-only
benchmark with a 256 KiB payload measured 2.046 ms and 591,468 allocated bytes
for the previous round trip, versus 0.000196 ms and 80 bytes for direct metadata
conversion. This isolates one removed cost; it is not an end-to-end speedup.

The Lab stays open when the last app closes. Recent successful launches remember
their path and hosting mode, with up to six local relaunch buttons. Ctrl+Shift+F
opens the control finder. Search matches names, IDs, types, values and available
actions; Enter invokes the first matching enabled control or focuses its text
field. Enter in a text field applies Set, and Escape returns to the preview.
Controls render in batches of 80, draft text survives filtering, and unchanged
snapshots avoid rebuilding the list. Failed input remains readable while normal
preview updates continue. See [performance and idea notes](app-lab-performance.md).

The final paired Discord worker measurement (40 samples after five warmups,
1920×1032 source, 1280-wide output, quality 82) measured medians of 43.07 ms for
the new path and 51.01 ms for the previous worker; p95 was 79.51 vs 81.81 ms.
These are local measurements, not a frame-rate guarantee. Win32 fixture checks
cover client cropping, child-crossing drags, release/cancel, single button
invocation, both wheel axes, resizing and independent system cursor position
inside isolation. Frontend checks cover coalescing, fractional motion,
frame-decode coordinate alignment, fitting and bounded idle refresh.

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
