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
