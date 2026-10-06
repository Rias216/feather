# App Lab improvements and next ideas

## Shipped

| Category | Idea | Result and tradeoff |
| --- | --- | --- |
| Latency | Move first, refine after a pause | Input uses quality 70 previews up to 1280 px; after 2.5 seconds, quality 82 and up to 2048 px restore detail. Native coordinates stay accurate. |
| Latency | Capture follows paint | One capture or decode at a time prevents an image queue and skipped paints when decoding is slow. Keyboard and pointer input keep their own lane. A failed/stalled decode requests fresh pixels. |
| Performance | Let static apps rest | Idle unchanged frames settle at 1 Hz instead of 4 Hz: 75% fewer capture requests at the settled limit. Input wakes the preview immediately; autonomous changes can take up to a second to be noticed. Hidden views stop polling. |
| Performance | Keep the payload once | Removed the Go JSON encode/decode round trip over an already-decoded preview. A 256 KiB conversion benchmark dropped from 591,468 B/op to 80 B/op, and about 2.046 ms to 196 ns. Capture, JPEG encoding and final delivery still have their own costs. |
| Performance | Search the snapshot, render a batch | Cache unchanged control-list renders; show 80 rows at a time while searching the entire returned snapshot. Additional rows are available on demand. |
| Ease of use | App launch shelf | Remember six successful launches and their modes. One click reopens an app. New users can try Notepad. Failed launches retain the entered path. Closing the last app keeps the Lab open. |
| Ease of use | A keyboard control finder | Ctrl+Shift+F finds controls without moving the pointer. Enter runs the first enabled result or focuses its edit field; Enter applies edits; Escape returns to the preview. Drafts survive filtering. |
| Ease of use | Explain the current operation | Launch/Attach and inspection show their pending state; preview timing includes decode/paint in the tooltip. Healthy preview frames do not erase input errors. |
| Agent workflow | Compact control overview | `snapshot --overview` shows navigation, buttons and inputs, including disabled controls, while omitting document/list rows. It filters the existing bounded traversal; full snapshots remain available. |
| Agent workflow | Wait for readiness inside a flow | `expect` supports `property:"enabled"` and `text:"true"/"false"`, so asynchronous form actions can be guarded without separate model rounds or fixed sleeps. |
| Agent workflow | Remove avoidable CLI detours | Subcommand help is handled locally; screenshot exports create parent directories; app/provider errors no longer suggest refreshing a healthy connection. The general skill prioritizes direct-shell commands and guarded batches. |

## Agent session review — 6 October 2026

The Antigravity CLI session `9d86b558-bdf5-43d7-b890-46ba1050552e` requested
opening GitHub Desktop in App Lab, committing the latest changes and pushing.
The transcript contains 30 tool calls, spanning roughly four minutes. It used
no checked flows. Repeated nested PowerShell quoting caused path and multiword
filter errors; separate process/resource/help checks delayed launch; diff rows
flooded observations; an export into a missing directory failed; and repeated
status/history checks continued after the push was already confirmed.

The fixes apply to all apps. The skill entrypoint is shorter and moves conditional
native details into a reference; it contains no application-specific recipes.
Regression checks cover local help without app requests, compact observations
that preserve disabled buttons, delayed button readiness, stopping before a
mutation after a failed readiness guard, and PNG export into nested directories.
The live native fixture passed, and a disposable GitHub Desktop profile completed
a readiness/invoke/postcondition flow with final overview in 238.914 ms
(5 of 28 controls shown). That measures a guarded Electron interaction; an
end-to-end agent commit/push run had not yet been remeasured in that first pass. The Go suite and skill
validator passed, and the native companion and Feather binary were rebuilt.

The follow-up now measures complete commit/push with fresh Antigravity agents:
the controlled baseline took 186.80 seconds and 18 tool calls. After removing
per-app guidance, the final shared-workflow runs took 87.76 and 151.89 seconds,
with 11 and 13 calls and no failed commands. Launch readiness, Squirrel runtime
resolution, graceful close, readable output, compact inventory and local
observation settling remove reproduced runtime friction across providers. See
[agent validation](app-lab-agent-validation.md) for all intermediate runs,
independent remote verification, limitations and the reusable test command.

## Promising next experiments

These are design proposals, not implemented features or measured gains.

1. **Latency: event-triggered preview wakeups.** Subscribe to UIA property,
   structure and focus events and wake an idle preview when the app changes.
   Coalesce event bursts, keep a polling fallback, and bind notifications to the
   current window generation. Microsoft documents these event types and notes
   that callbacks can arrive after unsubscribe. [UIA events](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-eventsforclients).
2. **Performance: send only changed regions.** Compare reusable pixel tiles and
   transmit small changed rectangles against a known frame revision. Refresh the
   whole frame when dimensions or the base revision differ. This is inspired by
   the dirty/move rectangle strategy documented for DXGI; adopting DXGI itself
   requires proving the App Lab's private and offscreen hosting behavior first.
   [Desktop Duplication API](https://learn.microsoft.com/en-us/windows/win32/direct3ddxgi/desktop-dup-api).
3. **Ease of use: reusable app workflows.** Save an app path, mode, fit setting
   and named native actions as a small workflow: "open editor, find project,
   run analysis." Re-resolve controls through current IDs and patterns on each
   launch. Give users editable steps and a visible result for every action.

## Research and validation

The native inspector already uses cached UIA properties. Keep that existing
batch retrieval approach rather than adding individual live property reads.
[Microsoft UIA caching](https://learn.microsoft.com/en-us/windows/win32/winauto/uiauto-cachingforclients).

The preview changes use asynchronous image decoding hints and visibility-aware
polling, consistent with [MDN image decoding](https://developer.mozilla.org/en-US/docs/Web/API/HTMLImageElement/decoding)
and [Page Visibility](https://developer.mozilla.org/en-US/docs/Web/API/Page_Visibility_API).

Validation covers frontend input ordering and recovery, native fixture gestures,
Unicode Set/Read, dialogs, independent pointers, window handoff in both hosting
modes, live browser launch/relaunch, keyboard actions and compact layout. The
conversion benchmark deliberately isolates the removed JSON work. No overall
frame-rate or input-latency guarantee is inferred from it.
