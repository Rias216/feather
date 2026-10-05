---
name: feather-app
description: >-
  Operate Windows desktop applications through Feather's APP tab and native
  UI Automation. Use when FEATHER_APP_URL is set and an agent needs to launch,
  attach, inspect, invoke, set or read native controls, or use app scripting.
---

# Feather native app controls

Use `feather app`; if unavailable, run FEATHER_APP_HELPER with `app` and the
same arguments. Connection credentials are inherited. Never print tokens.
If FEATHER_APP_URL is absent, this session has no app runner.
`feather app guide` has the full command/API reference.

## Target and verify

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
5. Never retry a timed-out mutation: its outcome may be unknown. Re-read state.
   Use `wait NAME --timeout MS` instead of guessing initialization delays.

## Commands

```text
feather app launch PATH [ARGS...]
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
feather app --app ID exec [--shell powershell|pwsh|cmd] COMMAND
feather app --app ID screenshot [FILE]
feather app --app ID dock true WIDTH HEIGHT [X Y]
feather app --app ID dock false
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

Chrome, Chromium, Edge, Brave and VS Code launches receive offscreen-rendering
and accessibility options. Attached or reused processes keep their original
options; launch browsers with a separate --user-data-dir if their preview stops
painting. Rejected provider actions are not replayed automatically.

Workers execute native UIA on MTA threads without PowerShell. Each window gets
independent control and capture workers; deadlines kill stuck workers without
replaying actions. A missing worker requires rebuilding via run.bat. The app
tab's searchable Read/Invoke/Set panel works even without preview pixels.

Session cleanup closes apps launched by the session and restores attached
windows to their original desktop position/styles. Explicit close requests
WM_CLOSE on attached apps without force-killing them. Refresh harness credentials
after Feather restarts; commands are never recovered into another owner's session.
