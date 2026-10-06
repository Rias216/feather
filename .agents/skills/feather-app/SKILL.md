---
name: feather-app
description: >-
  Operate Windows desktop applications through Feather's App Lab tab and native
  UI Automation. Use when FEATHER_APP_URL is set and an agent needs to launch,
  attach, inspect, invoke, set or read native controls, or use app scripting.
---

# Feather native app controls

## Fast start for agents

### Fewer agent round trips: checked flows

After discovering controls, send a whole known sequence with `flow FILE` or pipe
JSON to `app --app ID flow`. Use an array of steps or an object with `steps` and
optional `query` (filters the final text observation). No screenshots by default.

```json
{"query":"Applied","steps":[{"action":"fill","target":"id:101","text":"hello"},{"action":"invoke","target":"Apply"},{"action":"expect","target":"id:104","text":"Applied 1: hello"}]}
```

`expect` reads until exact text matches (default 1500 ms; `timeoutMs` up to 10000).
Use it before an action as a guard and after an action to verify asynchronous UI.
Flows allow 1–32 fill/read/invoke/press/focus/scroll/move/expect steps on one app.
All step types are validated before execution; errors stop the sequence. Responses
include completed count, skipped remainder and per-step results/timings. Successful
flows return existing evidence without another tree traversal. Failed flows add
fresh text state; `observe:true`, `query`, or `path` also observes after success.
CLI exits nonzero on a stopped flow but prints the full report first.
Actions are never replayed or rolled back; failed writes can have unknown outcomes.
This is an ordered sequence, not a transaction: other UI activity can interleave.
A root-window replacement stops subsequent steps; inspect and plan again.
Use exact names/ids for controls that are replaced by navigation, and refs where
names are ambiguous. `role:Text:Configure Git` narrows a duplicated label to its
control type (or use JSON `role:"Text"` with `target:"Configure Git"`).
To check a label rather than an editable value, use `expect` with `property:"name"`.
Example: `{"action":"expect","target":"role:Button:Cancel","property":"name","text":"Cancel"}`.
To include pixels, set top-level `path` to a screenshot file.
Unsupported canvas controls still require explicit coordinates or the app's own
API; do not assume a queued click/key means the intended effect happened.
For an explicit input route, use a coordinate click from fresh native bounds and
`{"action":"type","text":"text to append"}`, then an expect check. Untargeted
type posts input to focus; fill/set always require a target and replace text.
`click TARGET --via input` (JSON `via:"input"`) resolves current UIA bounds itself
and posts a window click. This can avoid slow provider invocation without vision.
Use it explicitly with postconditions; it never substitutes for a failed native
action. Disabled/offscreen/unusable targets are rejected. Default clicks use native
patterns. For empty fields: expect empty → click input via input → type → expect
value → click button via input → expect result. Input appends; it does not replace.

Use text first: `feather app list`, then `feather app --app ID snapshot`.
Snapshot prints compact controls with marks, refs, values, capabilities and bounds.
Use `snapshot --find TEXT` to search name/id/type/value, `--interactive` for enabled
visible controls with native patterns, and `--max 2000` for a larger tree.
Filtering happens after bounded traversal; a missing match is not proof of absence.
Marks retain their original numbers after filtering. Prefer refs for actions.
`snapshot --screenshot C:\\temp\\app.png` returns text and saves pixels in one call;
either observation can succeed independently, with explicit errors for the other.
Use your image-viewing tool on the saved file. `--json` returns structured metadata.
For pixels alone, use `screenshot FILE`; omitting FILE returns a large data URI.

Fast loop: snapshot → `fill REF "text"` → `invoke REF` → snapshot/read to verify.
Aliases: read=get, fill/set=type, invoke=click, press=key. Exact names work too.
For numeric AutomationIds use `id:101`; bare `101` means snapshot mark 101.
Screenshot paths resolve relative to the calling shell and return an absolute path.
Combined text/pixel observations share a root window but are not an atomic capture.
JSON uses the same targets: `{"action":"fill","app":"a1","target":"ref:WORKER:ELEMENT","text":"hello"}`.
In PowerShell, avoid nested JSON command-line escaping: pipe a JSON string to
`& $env:FEATHER_APP_HELPER app --app ID request`. CLI app selection is preserved.
Use coordinates from a fresh screenshot for custom canvases; use native refs for
accessible controls. These paths operate inside the app without the system cursor.

Use `feather app`; if unavailable, run FEATHER_APP_HELPER with `app` and the
same arguments. Connection credentials are inherited. Never print tokens.
If FEATHER_APP_URL is absent, this session has no app runner.
`feather app guide` has the full command/API reference.
Prefer that bundled guide after an upgrade; FEATHER_APP_GUIDE can refer to an
older, inherited temporary file. Do not enumerate credential environment values.
If the endpoint is stale after a restart, `feather app connections` lists saved
paths and URLs without tokens. Use `--connection FILE` to explicitly select the
intended Feather session, first checking it with `list`. Do not choose another
owner's connection merely because it responds. A failed mutation is not replayed.

On Windows, check which shell your terminal tool uses. In PowerShell, read the
guide with `Get-Content -LiteralPath $env:FEATHER_APP_GUIDE` and run the helper
with `& $env:FEATHER_APP_HELPER app list`. Environment variables use `$env:NAME`.
Use `Get-ChildItem` for files; Bash options such as `ls -la` and `/dev/null`
redirection do not work in PowerShell.

## Target and verify

Launch defaults to a private Windows desktop per instance: no taskbar window,
no input-desktop switch, and a cursor independent of the system pointer.
This isolates UI only; files, network, clipboard and user permissions remain
shared. Use `launch --mode compatibility PATH [ARGS...]` for apps that require
the normal desktop or reuse an existing process. Attach is compatibility mode.
Private-desktop apps cannot be detached or natively docked. Use their viewport.
Private desktops need no admin setup or Windows child sessions.
Launched apps keep their instance ID through updater/splash window replacement
in both modes. During a windowless transition, capture may report "changing
windows"; wait for controls and inspect again. Old refs, marks and HWNDs expire.
`wait NAME` follows window replacement while waiting for the named control.
If a preview shrinks to a title-bar-sized frame, inspect for an exposed Restore
or Maximize control and invoke it, then inspect again; minimized windows can
report unusable control bounds. Controls may be ready before the first painted
frame, so check a fresh capture before treating startup pixels as a failure.

1. Launch or attach, then inspect. Always use `--app ID` when several apps exist.
2. Prefer the `ref:WORKER:ELEMENT` from inspect for every follow-up action.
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
feather app launch [--mode isolated|compatibility] PATH [ARGS...]
feather app attach TITLE|PID
feather app list
feather app select ID
feather app close [ID]
feather app detach [ID]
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

Discord Canary: launch the executable under `%LOCALAPPDATA%/DiscordCanary/app-*`
(resolve the installed version), rather than `Update.exe`. Its updater hands off
to the main window under the same App Lab ID. Inspect after startup; Quick
Switcher, settings inputs and navigation tabs expose native UIA patterns.
In Quick Switcher, Escape first clears a nonempty query; a subsequent Escape
closes the switcher. Read the input/dialog state before interpreting this as
failed keyboard delivery.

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
Idle polling backs off to 250 ms and input wakes it immediately. The toolbar's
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
