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
