# App Lab private workspace

App Lab keeps agent interaction on a separate Windows desktop with a fresh
application profile. Apps run as the current Windows user with regular file and
network permissions. This is desktop separation, not a filesystem security
sandbox. It shares the Windows kernel and starts no VM or isolation service.

## Processes, profiles and files

Each launch creates a private desktop, disposable data directory and a
kill-on-close process job. The new process starts suspended; Feather verifies
its Windows user and assigns the owning job before resuming it. App Lab targets
only windows belonging to that job on its private desktop. Feather never calls
`SwitchDesktop` and never adopts an existing desktop process. Closing an app or
revoking its owner ends only that owned process tree.

Keyboard focus, agent pointer actions and native UI Automation stay on the
private desktop. Native apps block reading and writing the user's clipboard.
Chromium browsers and Electron apps share the Windows clipboard: adding job UI
restrictions prevents their renderer sandbox jobs from initializing. Their own
sandbox stays enabled, and their process tree stays in Feather's owning job.
The launch result's `isolation.clipboard` flag and the viewer tooltip report this
shared resource explicitly. Apps retain ordinary Windows permissions for files, network,
registry and other system resources; the private profile is a fresh default,
not a claim that arbitrary programs cannot access the user's account.

### Chromium renderer compatibility — 1 November 2026

The latest Brave/YouTube session opened a browser window but every document
renderer crashed. A local-page regression reproduced the failure. Removing the
owning job's clipboard UI restrictions allowed the same installed Brave
156.1.98.63 to render and respond to a checked button click. Windows
[job nesting and UI limits](https://learn.microsoft.com/en-us/windows/win32/procthread/nested-jobs)
conflict with [Chromium's renderer jobs](https://chromium.googlesource.com/chromium/src/+/main/docs/design/sandbox.md).

Recognized Chromium/Electron apps therefore use an owning kill-on-close job
without UI restrictions, and report `isolation.clipboard:true`. Their renderer
sandbox, separate desktop, fresh profile, clean environment and owner-scoped
process cleanup remain in effect. No `--no-sandbox`, GPU-disable or code-integrity
workaround is added. Native apps retain clipboard blocking. The isolation probe
checks both job policies directly and tests native clipboard denial; it avoids
reading the human's shared clipboard in the Chromium case.

Live YouTube verification in a fresh Brave profile observed video time advance
from 2.072 to 3.591 seconds and decoded-frame count from 43 to 112, with
`paused:false`, `readyState:4`, 854 × 480 video and no advertisement active.
Optional cookies were rejected and audio was muted for the test. The old
session's `jfKfPfyJRdk` recording separately returned "Video unavailable";
verification used Blender's public `aqz-KE-bpKQ` video instead.

```powershell
$env:FEATHER_NATIVE_HOST = (Resolve-Path bin).Path
$env:FEATHER_CHROMIUM_FIXTURE = 'C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe'
$env:FEATHER_LAB_ARTIFACTS = Join-Path (Get-Location) '.qa/brave-renderer'
go test ./internal/apphost -run '^TestPrivateChromiumRenderer$' -count=1 -v
# Optional live network/video check, in another disposable profile:
$env:FEATHER_YOUTUBE_VIDEO = 'https://www.youtube.com/watch?v=aqz-KE-bpKQ'
go test ./internal/apphost -run '^TestPrivateYouTubePlayback$' -count=1 -v
```

The live test saves `youtube-playback.json` and `youtube-playback.png` under the
artifact directory. Local renderer and native isolation tests do not depend on
YouTube availability.

The environment is built from a small list, with private APPDATA, LOCALAPPDATA,
USERPROFILE and temporary paths. Agent tokens, API keys and user PATH are not
inherited. Chromium receives its own `--user-data-dir`; host profile overrides
are rejected. Discord also receives a private data root and `--multi-instance`
so its normal desktop instance is not reused.

User-installed executables are copied into each app's own writable installation.
`--package DIR` copies adjacent dependencies, up to 512 MiB / 10,000 entries.
Links, reparse points and existing diagnostic logs are excluded from staging.
Original source files and ACLs are never changed. Standard Windows and Program
Files executables can use their existing installation when no package is given.
There is no shared mutable executable cache.

Discord's version-directory layout is preserved. Its disposable copy uses
installed local modules with updates disabled, without copying the host profile
or installer identity. The original installation and updater are unchanged.
Chromium's own sandbox remains enabled. Startup failures include the process
exit code and a bounded output tail; `diagnostics` can read the same output for
a live app without waiting for UI Automation.

`app exec` runs on the same private desktop with the fresh app environment and
regular file permissions. A nested job ends script children on cancellation or
completion. Output is bounded and read from the original open handle.
PowerShell starts on an `App:` drive rooted in private data. Windows execution
aliases cannot be assigned reliably to the owned process tree; use Windows
PowerShell, CMD or a directly installed pwsh executable.

Agents can exchange files through CLI/MCP:

```text
feather app launch --package C:\Tools\App C:\Tools\App\tool.exe
feather app --app a1 import C:\Work\input.bin inputs/input.bin
feather app --app a1 files inputs
feather app --app a1 exec --shell cmd "your-app-command"
feather app --app a1 export outputs/result.txt C:\Work\result.txt
```

These explicit copies accept regular files up to 128 MiB without overwriting.
A directory handle pinned before launch confines the file-exchange API to app
data, including junction and link races. The application itself retains normal
Windows file access. Export work before closing: cleanup discards private data,
profiles and installation copies.

## Viewer and controls

Isolated is the only launch mode. Other modes and attach/detach/dock requests
are rejected before starting or changing a process. An unsuccessful launch
never authorizes taking over a user's desktop app.

App Lab is a read-only viewer with local preview selection, the agent's cursor,
and pause/resume. The GUI channel accepts only frames and inventory reads.
Agents handle launching, input, dialogs, files and lifecycle through their
owner-scoped API. Selecting a preview never changes the agent's active app.

CLI, HTTP and MCP share the same request implementation. Launch returns the app
and controls; checked flows batch known actions and outcome guards. Window
replacement retains the app ID and expires old controls. Timed-out input is
never replayed. Screenshots are captured only when requested or shown in the
live preview. Hidden previews stop polling; unchanged frames back off.

## Validation

```powershell
./scripts/test-app-isolation.ps1
go test ./...
go test ./internal/apphost -run '^$' -bench 'BenchmarkAppLab|BenchmarkPrivateWorkspacePreparation' -benchtime=5x
```

The native probe verifies ordinary Windows tokens and file/network access,
private profile paths, a clean environment, native clipboard blocking, Chromium
job compatibility and normal
child permissions. Disposable desktop fixtures verify that isolated launches
leave existing desktop processes and replacement windows untouched, including
during cleanup. Input tests verify independent pointer/focus behavior.

Script/file tests cover explicit round trips, no overwrite, path traversal,
junction rejection, cleanup and cancellation of real descendants while app
controls remain responsive. Native and MCP workflows cover Unicode, checked
flows, dialogs, capture, window handoff and owner isolation. Viewer regressions
cover local-only tab selection, no input forwarding and capture scheduling.

A real Codex tile in Feather also launched Discord Canary 1.0.1290, followed its
updater-to-main-window handoff and observed the fresh login screen through
controls and a screenshot. No sign-in was performed. This validates that app
version; other applications can still require their own runtime dependencies.
