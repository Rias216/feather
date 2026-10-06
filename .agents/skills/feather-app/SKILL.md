---
name: feather-app
description: >-
  Operate Windows desktop applications in Feather App Lab through native UI
  Automation, compact text snapshots and checked action flows. Use when
  FEATHER_APP_URL is set or the user requests Feather App Lab.
---

# Feather App Lab

## Fast path

For routine action tasks, act on the current evidence, then report the result
and its proof briefly. Avoid an action-by-action recap or exploratory checklist.
Minimize model/tool round trips: discover → checked action batch → next batch
only at a decision boundary → one outcome verification.

Run directly in the current shell: in PowerShell use
`& $env:FEATHER_APP_HELPER app ...`. Do not nest `pwsh -Command` or inline JSON.
A healthy inherited connection needs no environment, help or resource probes.
Never print credential values. If FEATHER_APP_URL is absent, use `app connections`
and `--connection FILE` to select a known session, never another owner's session.

1. Run `app list` once, batching any necessary independent preflight reads in
   that same terminal call. Reuse supplied paths and context. Reuse the intended
   app, or run `app launch --overview --text PATH [ARGS...]` for ID and controls
   together. Isolated launch handles Electron accessibility and Squirrel stubs.
   If a known startup control is needed, add `--ready 'role:Button:LABEL'` before
   PATH. `readyError` retains the app; inspect it rather than relaunching.
2. For an existing app, use `app --app ID snapshot --overview`. It includes
   disabled buttons, inputs and navigation. Full `snapshot` or `--find TEXT`
   includes status labels, checkboxes and rows. Use `--max 2000` only if needed
   controls are missing from a truncated tree.
3. Send the known sequence as **one checked flow**. Fill verifies read-back;
   do not split fill/readiness/click/known postcondition into separate calls.
   If the next state is unknown, end the flow with `observe=$true; overview=$true`
   and continue from its returned controls. Do not snapshot the same state again
   or insert external checks when the UI already establishes the next step.
4. Verify the actual outcome once with UI evidence or an authoritative read-only
   check. If that check can prove completion, use it directly even if the UI is
   still busy. Batch all necessary final reads in **one terminal call** and stop
   when they prove success. A returned click or stable tree alone is not proof.
   Request screenshots only when pixels are needed.

## Checked flows

Pipe a PowerShell object converted to JSON (replace sample targets/text with
observed controls and an evidence-based outcome):

```powershell
@{
  steps = @(
    @{ action='fill'; target='id:101'; text='hello' }
    @{ action='expect'; target='role:Button:Apply'; property='enabled'; text='true'; timeoutMs=10000 }
    @{ action='invoke'; target='role:Button:Apply'; via='input' }
    @{ action='expect'; target='id:104'; text='Applied 1: hello'; timeoutMs=10000 }
  )
} | ConvertTo-Json -Depth 6 -Compress |
  & $env:FEATHER_APP_HELPER app --app a1 flow --text
```

If the next state is unknown, replace the last `expect` with root-level
`observe=$true; overview=$true` alongside `steps`. Never invent next-state labels.
Flows accept 1–32 steps: fill/read/invoke/press/focus/scroll/move/expect.
`expect` polls reads, default 1500 ms; use `timeoutMs=10000` for slow transitions.
Properties: `value` (default), exact `name`, or `enabled` (`text='true'/'false'`).
Use readiness guards rather than sleeps. `query` filters observations; `path`
adds a screenshot. Launch/flow observations settle locally for up to 2s.
`--text` preserves results, timings and errors; default output/API is JSON.

Use stable `id:ID` or exact `role:TYPE:NAME` across control replacement, and fresh
`ref:WORKER:ELEMENT` for ambiguous controls. Bare numbers are snapshot marks,
not AutomationIds. Refs/marks expire when controls are replaced.
Aliases: read=get, fill/set=targeted type, invoke=click, press=key.
Fill replaces and verifies; plain type appends at focus. Native invoke is the
default; Chromium/Electron invoke commonly costs ~2s. Prefer explicit
`via='input'` for exposed enabled controls: it resolves live UIA bounds without
pixels and rejects disabled/offscreen controls. Guard readiness and verify outcome.

## Recovery only when needed

A failed flow returns fresh text and completed/failed/skipped steps, exits
nonzero and never replays actions. A failed write may have happened; inspect
its outcome and resume only unfinished work. Root-window replacement stops
later steps. Launched IDs survive splash/updater handoff: use `wait NAME`
instead of sleeps or process/Win32 enumeration for startup/window-only trees.

Isolated Chromium/Electron launches get a fresh temporary profile automatically,
so the Lab instance does not share the desktop app's single-instance lock.
Profile sign-ins/settings are cleared on close; saved files outside it remain.
For persistent Lab settings, supply a dedicated `--user-data-dir=PATH`; explicit
profiles are retained. Sharing the desktop app's profile can restore the conflict.
Other single-instance apps can still hand off. Reuse the intended managed instance
or attach its visible window in compatibility mode; read launch errors before
retrying. Never force-kill by app name or cross owner boundaries. Put
transient artifacts in TEMP or ignored QA directories, outside committed work.
Private apps use the Lab viewport; compatibility uses the normal desktop.
Files/network/permissions remain shared; session close closes its launched apps.

For provider limitations, handoff or gestures, read
[native details](references/native-details.md) only as needed. `app guide` is
the full runtime reference; subcommand `--help` is local.
