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
median sequential-reply batch fell from 3,289.7 to 248.7 ms. The median unchanged
snapshot fell from 6.340 to 0.032 ms. Both versions finished with 21,931 DOM nodes.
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
