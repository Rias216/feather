# Generic app interaction improvements

The shared runtime contains no Paint.NET names, selectors, stored layouts or
drawing templates. Paint.NET was used as a difficult real canvas benchmark;
the APIs operate on the current app, controls, pixels and native coordinates.

## Shared capabilities

| Capability | Purpose |
| --- | --- |
| `capture:true` on launch/flow/input | Return pixels alongside existing evidence in one tool turn. `observe:false,capture:true` avoids a redundant UIA scan. |
| `screenshot` / capture with `landmarks:true` | Find up to four large flat-color rectangle candidates. Works across color palettes; these hints do not identify a canvas or document semantically. |
| `snapshot` with `geometry:true` | Return native client bounds alongside compact actionable selectors. |
| App-local cursor and surface metadata | Interpret the last input without moving the hardware pointer or showing coordinates from another modal surface. |
| `stroke` with native `points` | Deliver a complete bounded path in one operation; multiple paths can share one checked flow. |
| `stamp:true,spacing:N` | Place overlapping real brush clicks when a framework ignores held synthetic mouse moves. Use spacing at most half the committed brush width; clicks can create separate undo entries. |
| `fill` with `commit:"Enter"` or `"Tab"` | Apply a setting through the same observed field, rather than sending an unfocused key. |
| `fill` with `appFile:"relative-name"` | Bind a generated/imported private file to its absolute UI path. Does not create or save a file itself. |
| Owned-popup hit testing | Route input to this app's menu/popup child, instead of the root canvas underneath. No application-specific popup class is assumed. |
| Standard folders in fresh profiles | Avoid missing private Documents/Pictures/Desktop/etc. locations in common file dialogs. |

All paths are validated before the first gesture. Malformed trailing steps stop
a flow before earlier writes. Input never uses global cursor movement/injection.
Gestures stay on their initial child target, release on errors, and are not
replayed after uncertain outcomes. Optional capture failure retains completed
action evidence. Region analysis is opt-in and does not alter saved artwork.

## Real AGY results, 1 November 2026

Fresh conversations used Gemini 3.8 Flash Low and real Paint.NET 5.1.12 windows
on separate Feather private desktops. Final trials received only the
[generic canvas instructions](../.agents/skills/feather-app/references/canvas.md),
with no fixed canvas coordinates, program-specific selectors or predesigned art.
AGY planned the paths itself. Timing includes agent startup, drawing, saving,
exporting and the final response; independent verification follows timing.

| Run | Seconds | MCP calls | Result |
| --- | ---: | ---: | --- |
| Original baseline | 302.40 | 18 | Failed: timed out without an export; shell/Python detours |
| [Final house](../.qa/paint/fused-house-01/house.png) | 67.54 | 8 | Inspected PNG: walls, roof, door, two windows |
| [Final sailboat](../.qa/paint/fused-boat-01/boat.png) | 74.82 | 9 | Inspected PNG: hull, mast, triangular sail, three water lines |
| [Final face](../.qa/paint/fused-face-01/face.png) | 68.59 | 9 | Inspected PNG: round head, two eyes, nose, curved smile |
| Report Workbench | 38.72 | 4 | Verified CSV import, generated UI status, exact exported report bytes |

Each final drawing is an 800×600 exported PNG. All three final transcripts have
zero terminal calls and no non-Feather app tools. Reading the generated Feather
MCP definition is client discovery, not an application-control bypass. Raw
evidence lives in ignored `.qa/paint/fused-house-01`, `fused-boat-01`, and
`fused-face-01`: prompts, exact MCP manifests/policies, action traces, screenshots,
PNG exports and result JSON. These small samples demonstrate these tasks, not
a universal timing guarantee for every application or model.

## Restrictions and independent checks

The Feather-only evaluator supplies a launch-only AGY policy: allow its Feather
MCP tool/schema, deny commands, writes, web reading and browser actuation.
Normal user coding-agent settings are not changed. The policy probe confirmed
a requested harmless shell command was denied before execution while Feather's
`list` remained available. Deny precedence and policy syntax follow Google's
[CLI permission documentation](https://antigravity.google/docs/permissions?tab=cli).

Earlier unrestricted attempts are retained as failures. One recovery run
force-stopped Paint.NET processes outside its evaluation session. Prompt rules
were insufficient; this was an execution mistake, and no such run counts as a
passing result. The enforced policy was added before the three final trials.

Independent native tests cover a separate Win32 popup application, generic
edit/file bindings, complete gestures, cursor/surface coordinates, optional
capture isolation, flat-color regions across white/green/dark palettes, and
absence of global input APIs. A native painting probe derives its document from
current pixels and checks continuous ink, rather than accepting returned mouse
calls or a minimum dark-pixel count as subject recognition.

The ordinary Report Workbench import/generate/export scenario also passed
with this policy and shared MCP interface: `.qa/paint/universal-report-02`.
App Lab remains desktop separation with regular Windows file/network permissions;
it cannot adopt an existing desktop window, and the user must resolve a separate
single-instance application window when it prevents a private launch.
