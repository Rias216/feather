# Checked app flows

App Lab can execute a short control program locally instead of asking an agent
to inspect, act, and wait after every button press. Discover the controls once
with `snapshot`, then send `app({action:"flow",app:"a1",steps:[...]})` through
the [MCP interface](app-lab-mcp.md). Launch and flows return fresh controls by
default. The equivalent CLI is `feather app --app ID flow FILE`.
Piping JSON into `flow` also works. The HTTP API accepts the same object with
`"action":"flow"`.

```json
{
  "steps": [
    {"action":"expect", "target":"id:104", "text":"Ready"},
    {"action":"fill", "target":"id:101", "text":"hello"},
    {"action":"invoke", "target":"Apply"},
    {"action":"expect", "target":"id:104", "text":"Applied 1: hello"}
  ]
}
```

The first check is a precondition; the last is evidence that the action worked.
Checks poll read-only state for an exact match, including asynchronous updates.
The default deadline is 1500 ms, configurable per check through `timeoutMs` up
to 10000. Missing controls are polled; ambiguous or stale references stop the
flow so the agent can inspect again.

When an app repeats a label on multiple control types, use
`role:Text:Configure Git` or JSON `"role":"Text"` alongside the target. Use
`"property":"name"` in an expect step to check a button/container label rather
than its editable value. Name and value are deliberately distinct.

Use `"property":"enabled","text":"true"` to wait for a button to become
ready after filling a field. `"text":"false"` checks its disabled state.
This keeps fill, readiness, invoke and proof in one flow without fixed sleeps.
Invalid enabled expectations are rejected before any step runs.

Start discovery with `snapshot --overview` to see navigation, buttons and inputs,
including disabled controls, without diff/document/list rows. This filters the
same bounded traversal; use full snapshots or `--find` for status text, checkboxes
and file selections. `"observe":true,"overview":true` requests a compact final
observation from a flow. Full snapshots and `--interactive` retain their existing
behavior (`--interactive` excludes disabled controls).

For a new app, `launch --overview PATH [ARGS...]` combines launch and startup
discovery. It returns `{instance, observation}` and waits up to five seconds for
more than the root window. An observation timeout keeps the launched instance
and returns `observationError`; wait for the needed control using its app ID.
Ordinary launch retains the original instance response shape.
Add `--text` to launch or flow for readable controls and compact action evidence;
default structured JSON remains available. `snapshot --text` is also accepted.
`--ready TARGET` (JSON `ready`) waits up to five seconds for a known control to
be enabled before discovery. It is useful when initial navigation controls
appear before the task's data loads. A failed readiness check returns `readyError`
and retains the launched app; continue on that ID rather than launching again.

Exact postconditions need evidence. When an action introduces an unknown label,
use `observe:true, overview:true` to discover it before the next flow instead of
inventing a count or state label. Successful input posting by itself doesn't
prove the UI has finished changing.

A successful flow returns the existing action results, verification evidence,
and per-step timings. It does not capture pixels or re-walk the whole tree.
`observe:true` adds a final text snapshot; `query` filters that snapshot; `path`
adds an explicit screenshot. Successful observed flows without screenshots poll
for stable control state locally, with one second of initial observation and a
300 ms quiet period, capped at two seconds between provider reads. Semantic
revisions ignore changing refs/marks. Stability does not prove task completion.
A stopped flow always attempts a fresh text
snapshot and reports completed, failed, and skipped steps. The CLI prints this
report before exiting nonzero.

All action types are validated before execution. Flows contain 1–32 steps on
one app and support fill/read/invoke/press/focus/scroll/move/expect. Explicit
coordinate clicks can operate custom controls using recently observed bounds.
The original window is checked before each step. Window handoff, failed checks,
and provider errors stop execution without replaying mutations.

This is not a transaction: other app activity can interleave, completed actions
are not rolled back, and a failed write can have an unknown outcome. A completed
sequence means its calls returned; use `expect` to verify the intended effect,
especially after posted keys or coordinate clicks.

## Choosing the control path

| Available evidence | Control path |
| --- | --- |
| Native accessibility controls | Snapshot, exact refs/names/IDs, checked flow |
| Text updates asynchronously | `expect`, without another agent round trip |
| Replaced controls with stable IDs | `id:ID` resolves against current controls |
| Ambiguous names | Fresh snapshot refs; no first-match guessing |
| Custom canvas with no accessible controls | App API/scripting, or explicit visual input and verification |
| Need visual confirmation | Request a screenshot explicitly |

The interface does not make inaccessible apps semantic. The benefit comes from
reducing process launches, agent round trips, redundant observations, and image
processing where native evidence is sufficient.

## Hybrid input without screenshots

Some providers expose controls and fast reads but slow invoke/set operations.
An explicit `"via":"input"` click uses the target's current accessible bounds
to post window input. It rejects disabled, offscreen, or unusable targets and
never runs automatically after a failed native operation.

```json
{"steps":[
  {"action":"expect","target":"id:message","text":""},
  {"action":"click","target":"id:message","via":"input"},
  {"action":"type","text":"hello"},
  {"action":"expect","target":"id:message","text":"hello"},
  {"action":"click","target":"Apply message","via":"input"},
  {"action":"expect","target":"role:Text:Received: hello","text":"Received: hello"}
]}
```

This example appends into a known empty field. Use native `fill` to replace
arbitrary existing text. Input delivery is posted, so the checks are essential.
Live bounds remove agent-side coordinate arithmetic but do not make geometry
immune to concurrent layout changes or overlays. Native invocation remains the
default for semantic operations.
