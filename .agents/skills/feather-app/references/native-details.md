# Native control details

Read only for lifecycle recovery, provider behavior, viewport gestures or scripting.

## Target and verify

Launch starts a separate process on a private desktop with a fresh profile,
regular Windows file/network permissions. Chromium apps share the Windows
clipboard for renderer sandbox compatibility; other apps block host clipboard
access. The returned `isolation.clipboard` flag describes the actual app.
Children and app exec remain owned by the private session. No VM is started.
Use import/files/export for explicit file exchange; export before closing.
--package DIR copies dependencies into a private writable installation. Chromium
uses a fresh profile. Isolated is the only launch mode.
Existing desktop windows cannot be attached; detach and native docking are
unavailable. App Lab is a read-only viewer: people select previews or pause them,
while the agent handles all application input, files, dialogs and lifecycle.
Private desktops need no admin setup or Windows child sessions.
Launched apps keep their instance ID through updater/splash window replacement
inside isolation. During a windowless transition, capture may report "changing
windows"; wait for controls and inspect again. Old refs, marks and HWNDs expire.
`wait NAME` follows window replacement while waiting for the named control.
If a preview shrinks to a title-bar-sized frame, inspect for an exposed Restore
or Maximize control and invoke it, then inspect again; minimized windows can
report unusable control bounds. Controls may be ready before the first painted
frame, so check a fresh capture before treating startup pixels as a failure.

1. Launch, or list the agent's isolated apps, then inspect. Always use `--app ID` when several apps exist.
2. Prefer stable `id:ID` or exact `role:TYPE:NAME` across actions that replace
   controls. Use the fresh `ref:WORKER:ELEMENT` for ambiguous controls.
   Virtual controls may have no HWND, or many controls may share one. References
   expire if the provider rebuilds the control or its worker restarts.
3. Inspect includes hierarchy (`parentRef`, `depth`), values, bounds, enabled
   state and supported `patterns`. Use these native capabilities. Duplicate
   names/IDs are errors; use an exact reference to disambiguate them.
4. Targeted `type` replaces and verifies text through ValuePattern or verified
   WM_SETTEXT. Untargeted typing and plain keys are posted window input; read
   back state to verify delivery. Modified shortcuts use native menu commands
   when exposed; unsupported shortcuts return an error. Never assume success
   from queued messages alone.
   ValuePattern does not necessarily focus an Electron input. Send subsequent
   keys with the input ref (`key Esc ref:WORKER:ELEMENT`) to focus and route them.
5. Never retry a timed-out mutation: its outcome may be unknown. Re-read state.
   Use `wait NAME --timeout MS` instead of guessing initialization delays.

## Commands

```text
feather app launch [--package DIR] [--overview] [--ready TARGET] PATH [ARGS...]
feather app list
feather app select ID
feather app close [ID]
feather app --app ID inspect [--max N]
feather app --app ID annotate
feather app --app ID click TARGET
feather app --app ID type TARGET TEXT
feather app --app ID get TARGET
feather app --app ID focus TARGET
feather app --app ID wait NAME [--timeout MS]
feather app --app ID key KEY [TARGET]
feather app --app ID scroll [up|down|left|right] [STEPS]
feather app --app ID move X Y
feather app --app ID exec [--shell powershell|pwsh|cmd] COMMAND
feather app --app ID screenshot [FILE]
feather app --app ID dock true WIDTH HEIGHT [X Y]
feather app --app ID dock false
feather app session-status
```

TARGET: ref, mark from the last snapshot, hwnd:N, or exact name/AutomationId.
Inspect defaults to 300 nodes, supports --max up to 2000, and reports truncated.
Partial provider traversal returns incomplete and warnings; use the available
controls and refresh when missing controls are needed. Targeted text is written
once and read-back is polled briefly for asynchronous providers.
Explicit coordinates are available for human window gestures:
`feather app click X Y --button right --clicks 2`. Native actions never silently
fall back to remembered coordinates. Preview frames are JPEG; .png exports are encoded as PNG.

## Harness API

`feather app request JSON` sends a structured Request; without JSON it reads
one object from stdin. The same object goes to POST FEATHER_APP_URL/action with
a Bearer FEATHER_APP_TOKEN header. Examples:

```json
{"action":"get","app":"a1","ref":"ref:WORKER:ELEMENT"}
{"action":"scroll","app":"a1","ref":"ref:WORKER:ELEMENT","delta":-3}
{"action":"type","app":"a1","ref":"ref:WORKER:ELEMENT","text":"replacement"}
```

## Application coverage

Notepad and classic Win32 tools expose HWNDs and UIA controls. Electron apps
expose virtual UIA controls when accessibility is enabled; use references, not
HWNDs. For complex tools such as IDA and Ghidra, prefer their native scripting
interfaces for analysis work (`exec` does not inject scripts into an app).
For custom canvases or inaccessible controls, use the app's CLI/API/plugin.
UIA cannot invent native semantics that the app does not expose.

Chromium browsers, known Electron apps and executables beside `resources.pak`
and `icudtl.dat` receive offscreen-rendering and accessibility options. For an
unrecognized Chromium app, pass `--disable-backgrounding-occluded-windows` and
`--force-renderer-accessibility` explicitly. Attached or reused processes keep their original
options; launch browsers with a separate --user-data-dir if their preview stops
painting. Rejected provider actions are not replayed automatically.

Workers execute native UIA on MTA threads without PowerShell. Each window gets
independent control and capture workers; deadlines kill stuck workers without
replaying actions. A missing worker requires rebuilding via run.bat. The app
tab's searchable Read/Invoke/Set panel works even without preview pixels.

## Viewport interaction and performance

The viewport supports press/drag/release, double-click, horizontal and vertical
precision scrolling, paste and IME text. Drag moves coalesce while preserving
press/release order. Losing focus, hiding the view or changing apps releases the
pressed button in its original app. No gesture moves the system cursor.
For human use, **Fit app** resizes the native client to the available viewport
and follows view size changes until toggled off. Applications can enforce their
own minimum size. Close a modal dialog before fitting the main window.

Preview resolution follows display density, capped at 2048 pixels wide at JPEG
quality 82. One capture stays in flight; unchanged previews avoid image decode.
Idle polling backs off to 1 second and input wakes it immediately. The toolbar's
time is the preview request round trip, not end-to-end input/display latency;
its tooltip also gives worker capture time. A slow PrintWindow provider can
still dominate latency. Capture buffers are reused independently per worker.

Structured requests support `pointer` with `phase: down|move|up|cancel`, client
`x/y` and `button`; `scroll` accepts native `wheelDelta` units (120 per notch,
positive up or right for horizontal); `resize` accepts client `width/height`
from 64 to 4096. Use `window` from the current instance to reject input queued
before a root-window replacement. Keep gestures ordered and release them once;
never replay an uncertain press. Existing CLI `click` and scroll steps still work.

Session cleanup closes apps launched by the session and restores attached
windows to their original desktop position/styles. Explicit close requests
WM_CLOSE on attached apps without force-killing them. Refresh harness credentials
after Feather restarts; commands are never recovered into another owner's session.
