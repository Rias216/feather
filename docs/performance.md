# Sidebar and desktop performance

Feather uses Wails and the system WebView2 on Windows. Its renderer shares the
Chromium performance concerns of Electron, without an Electron main process.

The APP sidebar sends native input once and waits for each reply before sending
the next input. Adjacent text is combined while a request is pending. Frame
capture runs independently, and timed-out input is never automatically replayed.
Paste sends Unicode text directly. Preview coordinates and control marks use
native client dimensions, so reducing image resolution does not move click targets.
The control inspector beside the guide toggles clickable marks.

Frame requests include the revision last received by that viewer. The native
capture compares pixels before resizing, JPEG encoding, and base64 conversion.
An unchanged frame only returns metadata; a fresh viewer still receives pixels.
Resolution follows the sidebar width, polling eases off when idle, and input
wakes an idle poll promptly. Hidden views stop polling and rebuilding their tabs.

App registry callbacks publish a complete snapshot before notifying the session.
Background callbacks enqueue changes for the session loop. The GUI can read the
previous snapshot during a slow launch, and registry callbacks can safely read
the registry after close.

Display updates reuse repository discovery for one second. Directory changes
invalidate the cache immediately. Git action validation still discovers the
current repository directly. Desktop snapshots also avoid enumerating the
unused launcher wall; the command palette remains the launcher.

## Reproduce measurements

```powershell
go test ./internal/gui -run '^$' -bench '^BenchmarkBridge(State|Bytes)$' -benchmem
go test ./internal/apphost -run '^$' -bench '^BenchmarkFrameEncoding$' -benchmem
go test ./...
go test -race ./internal/apphost ./internal/core -run 'Test(FrameRevision|InstancesStay|RegistryCallback|AppWorkers)'
```

On an AMD Ryzen 5 2600 with Windows, the four-pane metadata snapshot fell from
1.37 ms / 83 KB allocated to 0.036 ms / 12 KB. A 1024×768 frame encoded at 640 px
wide took 11.9 ms / 1.5 MB for a full encode versus 1.85 ms / 252 bytes for the
unchanged path. These are component benchmarks, not whole-app frame-rate claims;
GDI capture and the native application's own rendering are additional work.

Regression tests cover input ordering, duplicate delivery, Unicode paste,
native coordinates, frame revisions, hidden polling, idle wakeups, stale replies,
tab ownership, and scaled control marks. A Windows integration test captures a
test-owned offscreen window using real GDI without touching a user application.

## Repository line counts

Status keeps at most 200 changed paths for display. Optional line counts now ask
Git to diff only those paths, including both sides of renames, rather than every
changed tracked file in the repository. Paths stay literal, and bounded batches
keep long path lists within Windows command-line limits. A failed batch leaves
its counts unknown; staged and working versions remain separate.

A disposable Windows fixture with 800 changed tracked files of about 74 KB each
measured full-repository numstat at 1,578 ms median versus 414 ms for the 200
retained paths (three alternating runs of each). Output fell from 14,400 to 3,600
bytes. This isolates one Git diff command, excluding status discovery, untracked
file reads and GUI rendering; repositories with fewer changed files have less
work to avoid.

Reproduce the bounded Go decoration path with:

```powershell
go test ./internal/repo -run '^$' -bench '^BenchmarkReadLineStatsDisplayLimit$' -benchmem -benchtime=3x
```

Regression checks include an omitted change whose index blob is unavailable,
long literal paths across batches, rename counts, partial staging and cancelled
reads. An unavailable change beyond the display limit no longer prevents line
counts for the displayed files.

## Git Review rendering

Review keeps a keyed article, header and body for each file. Metadata snapshots
reuse loaded diff results, and a reply for one file updates that file's body.
Closing a file releases its diff DOM and expanded markup; reopening can reuse
the raw diff. Hidden review panels defer markup work. Loading-token checks reject
replies from a branch selection that has since changed.

A private headless Chrome 155 fixture opened 24 files with 300 diff lines each,
delivered their 24 replies in sequence, then applied 50 distinct metadata
snapshots. Across five alternating baseline/current trials after warmup, the
median sequential-reply batch fell from 3,141.0 to 239.5 ms. The median unchanged
snapshot fell from 6.240 to 0.038 ms. Both versions finished with 21,931 DOM nodes.
Sequential diff parses fell from 300 to 24; unchanged snapshots went from 1,200
parses and 50 HTML assignments to zero of each. An early file's first diff line
survived all 23 later replies with the new renderer.

These timings measure the synchronous Git panel factory in a real DOM, including
forced layout. They exclude the Go bridge, terminal rendering, asynchronous
painting and native application work, and do not establish whole-app frame rate
or OS CPU usage. Raw local evidence is
`.qa/performance/review-browser-bench-results.json`; the similarly named
`-contended-results.json` is not used for these measurements.

Reproduce the Chrome workload against the original revision (Node 22 or later
and an installed Chrome, Edge or Chromium are required):

```powershell
node scripts/benchmark-review.cjs --baseline b2af17f95d0be0efbc1ff48602958e5bed8e6ce6 --output .qa/performance/review-browser-bench-results.json
```

The tracked frontend regression fixture also reproduces the work counts:

```powershell
node internal/gui/testdata/frontend_runtime.cjs internal/gui/assets/app.js --git-benchmark
go test ./internal/gui -run '^TestFrontendRuntime$' -count=1
```

The Node fixture uses a mock DOM, so its wall times should not be compared with
the Chrome measurements.

## Unvisited terminal sessions

Each live terminal keeps its xterm parser and scrollback, including sessions
that have not been viewed. DOM, canvas rendering, and viewport services now
start when that terminal first becomes visible, either in its session or in
Overview. Background bytes and size changes still reach the same parser in
order. Closing an unvisited terminal disposes that parser without opening it.
Already viewed terminals retain their renderers when hidden.

A private headless Chrome 155 fixture applied the first state for 64 terminals
across 16 sessions, with four terminals visible. Across five alternating fresh
page trials after warming both versions, median synchronous state application
plus forced layout fell from 578.3 to 86.9 ms. Both versions retained 64 parsers;
initial renderers fell from 64 to four, canvas elements from 256 to 16, and
canvas backing pixels from 37,105,152 to 2,319,072. JS heap growth measured after
GC fell from 9.87 to 6.65 MB. Canvas backing pixels are reported separately from
JS heap; these measurements do not establish total OS or GPU memory savings.

Every trial also wrote background output, resized the hidden terminal, and
verified exact buffer contents, geometry, and scroll position after its first
reveal. Opening Overview then initialized all 64 renderers while preserving
every parser instance. The comparison uses the unchanged original `app.js` at
`b2af17f95d0be0efbc1ff48602958e5bed8e6ce6`; other assets are identical between
versions. Font measurement, the Go bridge, process startup, and asynchronous
paint are excluded from the setup timing. The fixture does not issue native
application commands.

```powershell
node scripts/benchmark-terminals.cjs --baseline b2af17f95d0be0efbc1ff48602958e5bed8e6ce6 --output .qa/performance/terminal-browser-bench-results.json
go test ./internal/gui -run '^TestFrontendRuntime$' -count=1
```

Raw local evidence is `.qa/performance/terminal-browser-bench-results.json`.

## Workspace resize updates

The status bar updates the focused terminal's dimensions in place. Resizing a
window, sidebar or tile no longer rebuilds every terminal chip and action button
just to change that readout. Returning from Overview also clears its temporary
card attributes only when present.

A private headless Chrome 155 fixture resized 16 visible terminals with existing
scrollback 60 times. Across five alternating fresh-page trials after warmup,
median synchronous state application plus forced layout fell from 389.5 to
277.4 ms (28.8% less work time). Median Chromium layout duration fell from 96.8
to 58.2 ms. A separate DOM observation of the same workload counted 60 status
bar replacements before and zero afterward; every existing status button
survived the updated path.

Every trial verifies parser identity, exact scrollback text and final terminal
dimensions. These are component measurements of frontend state application,
xterm resizing and forced layout, excluding the Go bridge, PTY redraws and
asynchronous paint; they do not establish whole-app frame rate. The companion
`updates` workload checks 120 identical fresh metadata snapshots. Both versions
already avoid layout in that workload.

```powershell
node scripts/benchmark-terminals.cjs --baseline 1e84b59 --workload resize --output .qa/performance/terminal-resize-results.json
node scripts/benchmark-terminals.cjs --baseline 1e84b59 --workload updates --output .qa/performance/terminal-updates-results.json
go test ./internal/gui -run '^TestFrontendRuntime$' -count=1
```

The benchmark accepts `--profile PATH` to capture a Chromium CPU profile of the
last current-version resize or metadata trial. Profiling adds overhead; omit
that option when collecting comparison timings.

## Terminal drawing during live output

The canvas renderer clips foreground glyphs once per painted row. Previously,
every glyph saved the canvas state, built the same row clip and restored it.
Atlas lookup, colors, glyph positions and paint order are unchanged. Empty rows
add no clips; cursor drawing keeps its original clipping. The row batch restores
its canvas state even if drawing throws.

A native Windows fixture runs the actual WebView2, Wails bridge, Go routing,
ConPTY and four Node.js terminals. It injects DOM keydown events and waits for
each exact echo to parse, then for xterm's render callback. During changing
output from all four panes at about 0.30 MiB/s combined, five alternating
fresh-process comparisons after warmup measured median per-run key-to-render
delay at 30.1 ms before and 20.0 ms after
(33.6% lower). The median per-run 95th percentile fell from 44.1 to 31.5 ms.
Idle median delay was 21.3 ms in both versions.

CDP renderer task time per MiB of parsed output fell from 2,780 to 2,259 ms
(18.7% less work); script time fell from 1,455 to 1,139 ms per MiB. These counters
cover the WebView's main thread, excluding Go, ConPTY and the fixture processes'
CPU. Key timing begins at the DOM event and ends at the terminal render callback,
excluding the physical input device and display presentation. Each measured run
has 35 keys per phase after five warmup keys, with no CPU profiler active. Both
builds use the current source tree and differ only in the addon under comparison;
a test-only Go overlay enables a private debugging port for each. Every run
checks the embedded addon hash and exact, consecutive echo numbers.

A separate real-browser test compares every RGBA byte across all terminal canvas
layers. All 64 scenes matched, comparing 167,467,008 bytes at display scales 1,
1.25, 1.5 and 2, both with default GPU settings and with GPU disabled. Coverage
includes fractional letter spacing, glyph rescaling, Unicode, combining marks,
box glyphs, colors, selections, decorations, block/underline/bar cursors, partial
writes, resizing, scrollback and theme changes. In its final partial-screen
refresh, clip calls fell from 82 to three while all 82 glyph draw calls remained.

```powershell
node scripts/benchmark-workflow.cjs --baseline 1e84b59 --output .qa/performance/workflow-canvas-results.json
node scripts/test-terminal-canvas.cjs --baseline 1e84b59 --output .qa/performance/canvas-pixel-gpu-results.json
node scripts/test-terminal-canvas.cjs --baseline 1e84b59 --gpu disabled --output .qa/performance/canvas-pixel-results.json
```

The workflow benchmark requires Windows, WebView2, Go and Node.js 22 or later.
It opens disposable Feather windows with separate profiles and test-owned
process trees. The canvas test requires Chrome, Edge or Chromium. Run these
separately from other browser tests and benchmarks. Both commands accept a saved
addon file as the baseline; the canvas test also accepts `--browser PATH`.
For investigation, the workflow benchmark accepts `--profile PATH` for the last
current-version run. Leave profiling off when comparing timings.

## Stationary Overview

Overview retains its projected hit targets, lighting and shadows while terminal
metadata changes. Camera movement, selection and hover lifts, layout, theme,
display scale, recreated terminal cards and replaced session labels invalidate
the scenery. Reopening Overview or restoring a canvas context redraws it too.
Terminal parsers and renderers continue receiving live output independently.
Unchanged count and zoom labels also keep their existing text nodes.

In a private headless Chrome 155 scene with 64 terminals across 16 sessions,
50 metadata updates changed a terminal title while the camera stood still.
Across five alternating fresh-page trials after warmup, median synchronous
update time fell from 263.5 to 81.9 ms (68.9% less work time). Scenery canvas
clears fell from 100 to zero, and Chromium layout passes from 150 to 50.
The final before/after screenshot PNGs were byte-identical.

Every trial verifies all 64 parser identities, exact terminal text, dimensions
and finite projected hit targets. The frontend regression fixture additionally
exercises clicking after cached updates, reopening, changed scene inputs and
canvas restoration. These timings include frontend state application and canvas
drawing calls plus forced layout, excluding the Go bridge, PTY output and
asynchronous rasterization. They do not measure whole-app CPU or frame rate.

```powershell
node scripts/benchmark-terminals.cjs --baseline 1e84b59 --workload overview --output .qa/performance/overview-results.json
go test ./internal/gui -run '^TestFrontendRuntime$' -count=1
```

Raw local evidence and the two screenshots are in `.qa/performance/` with the
`overview-results` prefix. The benchmark also accepts `--profile PATH` for this
workload; leave profiling off for timing comparisons.

## Sidebar previews during Overview

Overview hides the browser and native-app sidebar. Opening it now stops further
preview polling and browser viewport resize requests, cancels the browser's
pending preview, and invalidates a pending native image decode before it paints.
A native capture already running may finish and update its cache without
starting another decode or capture. Closing Overview resumes the current view,
applies its viewport size and requests fresh pixels. Accepted native text still
drains to its original session and app; a held pointer is released on entry.

In a private headless Chrome 155 fixture, each sidebar spent two seconds hidden
behind Overview while terminal output and metadata updated on a 100 ms timer.
Across five alternating fresh-page trials after warmup, median new browser
capture requests fell from 5 to zero, and native capture requests from 60 to zero.
Native image decodes and canvas paints fell from 59 each to zero. Every trial
verified live terminal output and loaded a fresh preview after leaving Overview.

This uses the actual frontend, DOM and image loading with simulated changing
640-by-360 frame replies after 10 ms. It counts requests, native `Image` creations
and native canvas paints, excluding real native capture and the Go bridge; it
does not measure whole-app CPU, frame rate or input latency. The regression
fixture also covers capture/decode completion while hidden, stale replies,
session replacement, queued typing without replay, and pointer cancellation.

```powershell
node scripts/benchmark-terminals.cjs --baseline .qa/performance/preview-before.js --workload previews --output .qa/performance/overview-preview-results.json
go test ./internal/gui -run '^TestFrontendRuntime$' -count=1
```

The saved local baseline is the frontend immediately before this change, with
SHA-256 `110d5cc6feaecc171d11b11c1b12a16c11322786c9b822ad5a2cc230631acab8`.
Raw counts and per-trial validation are in
`.qa/performance/overview-preview-results.json`.

## Browser input and preview handoff

Sidebar browser requests use a FIFO per session and owner. A slow navigation or
preview for one owner no longer holds another owner's input in the GUI queue.
Every tab of an owner shares its FIFO. Lanes accept 64 queued jobs plus the
running job, report correlated overload errors, and disappear when empty. They
share the dispatcher implementation used by native app requests.

Live sidebar text, keys, pointer and scroll events omit the extra page-metadata
read after each input. The next preview refreshes the title, scroll position and
annotation anchors. Agent/API requests retain their immediate metadata refresh.
A live Chrome component benchmark with five 50-operation runs per path measured
two CDP requests per text insertion before versus one afterward. Median Go
allocation fell from 7,503 to 2,879 bytes per operation. Each run verifies the
exact resulting input text.
This compares the former `Do` path with the sidebar's `DoInput` path in one
manager, excluding the WebView, GUI queue, preview capture and asynchronous paint.

Successful typing, clicks, drags and scrolling request a preview with a 50 ms
minimum capture gap. Pointer hover uses 200 ms, while ordinary polling retains
its 350 ms interval. Hints coalesce, and a frame
already queued after an interaction satisfies its hint. The frontend fixture
checks this scheduling separately from Chrome execution time; 50 ms is not an
end-to-end input latency guarantee.

Changing tabs or sessions, hiding the view, closing a tab, and a preview timeout
cancel the wait on the obsolete preview. A new selection can request its frame
without awaiting the old reply. Cancellation is scoped to the original session,
owner, tab and request ID, and applies only to previews. Late replies are ignored;
input is sent once and retains its order. Cancelled previews preserve page error
state and leave the browser transport usable for subsequent input.
Once a preview message starts writing, it completes that message using its
original deadline before abandoning the reply. Cancellation while waiting for
the write gate stays immediate. A stalled partial write still ends at its
transport deadline. Pipe fixtures verify cancellation both during the write and
while waiting for a preview reply, followed by successful input on the same pipe.

```powershell
go test ./internal/browse -run '^$' -bench '^BenchmarkBrowserLiveInput$' -benchmem -benchtime=50x -count=5
go test -race ./internal/gui -run 'Test(Browser|ExpiredBrowserInput|AppQueue)' -count=3
go test -race ./internal/browse -run '^Test(LiveBrowserInput|CancelledBrowserPreview|Preview|BrowserBlockedWrite|BrowserCloseReleases)' -count=3
go test ./internal/gui -run '^TestFrontendRuntime$' -count=1
```

Raw local component timings are `.qa/performance/browser-input-bench.txt`. Run
Chrome benchmarks separately from other tests that launch browsers. Regression
coverage includes owner/session isolation, FIFO and overload handling, expired
input, preview cancellation and cleanup, Unicode, metadata refresh, bounded
preview hints, hidden views, stale replies and minimum capture spacing.

## App request lifetime and browser recovery

The app request dispatcher keeps independent FIFO lanes for owners and frame
requests, then releases a lane as soon as it has no queued or running work.
Each active lane accepts at most 64 queued requests plus the running request;
overload returns a correlated error. Requests on other lanes can still proceed.

An isolated same-process fixture completed 1,000 transient frame routes while
leaving the dispatcher open. Across three alternating runs, the previous design
retained 1,001 idle goroutines and 82.18–82.74 MB of heap, plus 10.1–16.4 MB of
stack growth. The current design retained one dispatcher goroutine and roughly
zero additional heap after GC. The previous per-route 64-entry channel held
large request structs; completing a route now releases that allocation. This is
a route-lifetime stress test, not a claim about a typical session's total memory.
Raw local evidence is `.qa/backend-perf/app-queue-retention.txt`.

The tracked lifetime regression exercises 3,001 routes and checks both idle
worker bounds and manager collection:

```powershell
go test ./internal/gui -run '^TestAppQueueTransientRoutesReleaseWorkersAndManagers$' -count=1 -v
```

Browser pipe writes no longer hold the response-registry lock. Cancellation can
close a blocked pipe and release callers; cancellation while merely waiting to
write leaves the transport usable. Chrome profile cleanup retries transient
Windows sharing errors for up to two seconds after process exit. A live recovery
fixture reproduced a lingering Crashpad mapping before the retry change and
passed repeated isolated normal and race runs afterward. Browser tests that
launch Chrome should run separately from browser performance measurements.

## Repository polling and Windows change notifications

Sessions watching the same worktree share one status read. On local fixed
Windows volumes, recursive change notifications now let unchanged worktrees
use the existing 15-second fallback even when a pane has long-lived children
and is classified as running. File or Git metadata notifications request a
refresh with the normal two-second minimum interval. The existing one-second
session tick samples notifications; explicit Git actions still read and
validate Git directly and publish their results immediately.

Each worktree owns at most three notification handles and no watcher goroutine.
Ordinary repositories need one handle; a typical linked worktree needs two,
covering its files and the external common Git directory, including its
per-worktree index and HEAD. Replacing `.git` or `commondir` rebinds metadata
handles. The last session leaving a worktree, or window shutdown, closes them.
Network/non-fixed volumes and notification failures retain ordinary polling.
The 15-second fallback also covers changes outside the watched directories,
such as global ignore configuration or files reached through directory links.
It is a recovery bound between poll attempts, excluding Git execution time.

A real-Git Windows fixture held eight sessions on one unchanged, dirty worktree
with panes classified as running. Over 14 seconds of one-second display ticks,
the polling baseline launched 21 Git commands; notifications launched three
(85.7% fewer). A subsequent file edit refreshed line counts in 221.6 ms for the
baseline and 206.5 ms with notifications. That final probe samples every 10 ms;
the real display can add up to one second before sampling the notification,
plus any remaining two-second refresh throttle and Git execution time. These
are process counts and component timings, not whole-app CPU measurements.
Raw local evidence is `.qa/backend-perf/repo-notifications-current.txt`.

```powershell
go test ./internal/core -run '^TestRepo(Poll|Watch|ChangeMonitor)' -count=1
go test -race ./internal/core -run '^TestRepo(Poll|Watch|ChangeMonitor)' -count=3
```

The opt-in process-count fixture uses a Git forwarding executable in
`FEATHER_TEST_GIT_PROXY_DIR` that records each invocation in
`FEATHER_TEST_GIT_LOG` and delegates to `FEATHER_TEST_REAL_GIT`:

```powershell
go test ./internal/core -run '^TestQARepoPollingNotifications$' -v -count=1
```
