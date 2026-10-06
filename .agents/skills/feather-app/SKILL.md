---
name: feather-app
description: >-
  Operate Windows desktop applications in Feather App Lab through native UI
  Automation, compact text snapshots and checked action flows. Use when
  FEATHER_APP_URL is set or the user requests Feather App Lab.
---

# Feather App Lab

## Fast path

Run commands directly in the terminal's current shell. In PowerShell use
`& $env:FEATHER_APP_HELPER app ...`; do not wrap each call in another
`pwsh -Command` (nested quoting breaks paths, multiword targets and JSON).
Never enumerate credential environment values. Test only presence if needed.
If FEATHER_APP_URL is absent, use `app connections` and explicitly select a
known session with `--connection FILE`; do not choose an unrelated owner's session.

1. `app list` once. Reuse the intended app, or resolve its executable and launch.
   Default isolated mode works for Electron apps;
   rendering/accessibility flags are automatic. Skip process/resource checks
   and extra guide reads when this skill supplies the needed command.
2. `app --app ID snapshot --overview` gives navigation, buttons and inputs,
   including disabled controls. Full `snapshot` includes document/list rows;
   use `--find TEXT` for status labels, checkboxes or file selection. `--max 2000`
   expands a truncated tree only when a needed control is missing.
3. Send the known sequence as **one checked flow**, with readiness and outcome
   checks. Continue at an actual decision boundary, such as an unexpected dialog.
   Do not split fill, read-back, readiness, click and its known postcondition
   into separate model/tool rounds. Native fill already verifies read-back.
4. Verify the final outcome once. Prefer text/UI state or a read-only app-specific
   check. Do not take screenshots or repeat status/history checks once evidence
   establishes success. Request pixels when visual layout is actually needed.

Batch independent setup/read-only checks in one terminal call. Put transient
artifacts under `$env:TEMP` or an ignored QA directory, outside the changes being
committed. Screenshot exports create missing parent directories.

For window handoff, custom controls, native provider limitations or viewport
interaction, read [native details](references/native-details.md) as needed.
`app guide` has the current complete runtime reference; subcommand `--help` is local.

## Checked flows

Pipe a PowerShell object converted to JSON; this avoids command-line JSON escaping:

```powershell
@{
  steps = @(
    @{ action='fill'; target='id:101'; text='hello' }
    @{ action='expect'; target='role:Button:Apply'; property='enabled'; text='true' }
    @{ action='invoke'; target='role:Button:Apply' }
    @{ action='expect'; target='id:104'; text='Applied 1: hello' }
  )
} | ConvertTo-Json -Depth 6 -Compress |
  & $env:FEATHER_APP_HELPER app --app a1 flow
```

Flows accept 1–32 steps: fill/read/invoke/press/focus/scroll/move/expect.
`expect` polls read-only state, default 1500 ms, `timeoutMs` up to 10000.
Properties: `value` (default), `name` (exact label), `enabled` (`text:'true'/'false'`).
Use enabled checks for asynchronous buttons instead of fixed sleeps or snapshots.
Name/value checks can wait for a known replacement control to appear.

Successful flows return action results and timings without another tree walk.
`observe:true` adds final text; `overview:true` keeps it compact. `query` filters
final text; `path` explicitly adds a screenshot. Failures return fresh text and
completed/failed/skipped steps. CLI exits nonzero after printing the report.
All step types/targets are validated before execution. Actions are not rolled
back or replayed: inspect a failed write's outcome before continuing, and resume
only the unfinished portion. A root-window replacement stops later steps.

## Targets and input

Use stable `id:ID` or exact `role:TYPE:NAME` in flows whose controls are replaced;
use fresh `ref:WORKER:ELEMENT` for ambiguous controls. Bare integers are snapshot
marks, not AutomationIds. Refs/marks expire when the provider replaces controls.

Aliases: read=get, fill/set=targeted type, invoke=click, press=key.
Targeted fill replaces text and verifies it; plain type appends at focus.
Native invocation is the default. For a known slow Electron invoke provider,
explicit `via:'input'` clicks resolve live UIA bounds without screenshots. Guard
with readiness and verify the result. This route rejects disabled/offscreen
controls and never runs automatically after a failed native action.

Launched apps keep their ID through updater/splash replacement. Use `wait NAME`
for startup/handoff rather than fixed delays. Private desktop apps use App Lab's
viewport; attach/compatibility mode uses the normal desktop. Files, network and
permissions remain shared. Closing a session closes its launched apps.
