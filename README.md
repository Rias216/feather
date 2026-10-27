# feather

A tiling harness for coding agents. Run Claude Code, Codex, opencode, Gemini,
aider — or anything else with a command line — side by side in one tiled
workspace, in your terminal or in a window of its own.

Five things it does that a terminal multiplexer does not:

- **Prompt several agents at once.** Mark the panes you want, type once, and the
  same question goes to all of them. Watch them work in parallel, compare the
  answers.
- **Keep several sessions in one window.** A session is a layout, its panes and
  its own working directory. They all keep running whether or not you are
  looking at them; the rail down the left says which are busy, and switching is
  a change of what is on screen rather than a restart.
- **Give agents a sidebar browser.** `ctrl+b b` opens the focused agent's
  isolated tab. Agents can navigate, inspect, click, type, evaluate JavaScript
  and capture screenshots through the bundled helper.
- **Give agents native desktop apps in the sidebar.** Agents can launch or
  attach to any desktop application (IDA Pro, Ghidra, debuggers, tools) in an
  App Lab tab. Launches run on a private Windows desktop with no taskbar window
  and an independent pointer. Agents inspect controls, click, type, and run headless
  scripts via native UI Automation without fragile vision or coordinate guessing.
- **Say which one needs you.** The panel down the right leads with whichever
  tile has stopped and is waiting on a person, then what each one is doing and
  the last line it printed, then every file the agents have changed. A window
  full of scrolling text tells you none of that; this does.


## Start here

On Windows, **double-click `run.bat`**. It builds if it needs to, then opens the
window. Go builds the app. Chrome, Chromium, or Edge is also needed for browser tabs.

The first time it runs, feather introduces itself: what it is for, which agents
it can actually find on your PATH, and the four keys worth knowing. Press
`enter` there to write a starter config, or `esc` to skip. You can bring it back
any time from the palette — `ctrl+b p`, then type *getting started*.

Keep `run.bat` on your PATH and call it from whatever you are working on; panes
start in the directory you ran it from.

```bat
run.bat                    :: build if needed, open the window
run.bat --tui              :: stay in this console
run.bat claude codex       :: two agents, side by side
```

## Build

Needs Go 1.24 or newer. There is no frontend build step — the window mode's
assets are embedded in the binary.

```bash
go build -o bin/feather ./cmd/feather
```

Window mode uses the system webview (WebView2 on Windows, WebKit on macOS and
Linux), so there is no bundled browser to ship.

In window mode, the **Settings** gear opens **General visuals** (interface
theme, accent, font, corners, contrast and motion) and **Terminal backgrounds**.
The **Background** shortcut opens the background tab directly. Choose a built-in
image or import your own, then use **Reference** for ordered dithering and a
dark fade, or customize the texture, strength, colors, fit and position.
Backgrounds can apply to the workspace, a session, or one terminal. Terminals
using the same image share one continuous wallpaper across their boundaries.
**Plain** restores the solid terminal theme. See [visual settings](docs/visual-settings.md).

## Use

```bash
feather                          # one shell, or whatever default_preset says
feather claude codex             # two agents, side by side
feather -l grid claude codex gemini aider
feather run cockpit              # a named layout from your config
feather -- npm run dev           # any command at all
feather --gui claude codex       # the same thing, in its own window
feather ls                       # what is configured, and what is on PATH
feather init                     # write a starter config
```

Naming several agents on one command line gives them equal space — columns for
two or three, a grid for four or more. Splitting by hand halves whichever pane
you split from, the way a multiplexer does.

On Windows, `--gui` detaches into its own `feather.exe` process and the terminal
returns at once. End that process in Task Manager or Process Hacker to close
its entire process tree, including WebView2, sidebar browsers and launched
agents and apps. Feather and its native helper carry the Feather icon.
WebView2 requires separate child processes; Windows controls their visual
grouping in Task Manager. Each Feather instance owns its browser processes,
so ending one instance leaves other instances running.

Set `FEATHER_DETACHED=1` to keep the window attached to its console instead.
The terminal UI always stays in the console it was started from. If a restrictive
process sandbox prevents Windows job ownership, Feather keeps running with normal
session cleanup and records the limitation in `%LOCALAPPDATA%\feather\process.log`.

## Keys

Everything is under a leader key, `ctrl+b` by default. Press it, then:

| | |
|---|---|
| `p` | command palette (fuzzy: agents, pages, presets, commands) |
| `c` `o` `u` `g` `a` `s` | launch the agent bound to that key |
| `b` | open focused agent browser in sidebar |
| `d` | change workspace directory for future launches |
| `D` | restart focused agent in a directory, with confirmation |
| `S` | new session · `,` `.` previous / next |
| `w` | show or hide the sidebar (`W` cycles its four views) |
| `\` or `\|` | split beside |
| `-` or `_` | split below |
| `h` `j` `k` `l` | focus left / down / up / right |
| `tab` | next pane (`shift+tab` for previous) |
| `1`…`9` | focus by number |
| `<` `>` | move this pane in the layout |
| `H` `J` `K` `L` | grow toward that side |
| `space` | cycle columns → rows → grid → main-stack |
| `z` | zoom |
| `r` | rotate the surrounding split |
| `=` | even out every split |
| `m` | mark this pane |
| `M` | mark or unmark all |
| `enter` | **prompt every marked pane at once** |
| `alt+enter` | send the prompt without pressing return |
| `[` | read scrollback |
| `x` | close · `R` restart a finished pane |
| `?` | the same list, on screen |
| `q` | quit |
| `ctrl+b` | send the leader key itself to the pane |

Panes stay on screen after their program exits, showing the exit code, so you
can read whatever went wrong. `R` runs it again.

The mouse works too, and in window mode it does the whole of the tiling:

- **Drag a tile by its header** onto another tile's edge to move it there. The
  side edges put it beside; the top and bottom edges open a row, which is how a
  column of tiles becomes a grid and back again.
- **New agent** in the sidebar opens the command palette to launch an agent,
  shell, browser, or preset beside the focused tile.
- **Drag the handle in the gap** between two tiles to resize them. Double-click
  it to even everything out.
- Click to focus, wheel to scroll back. A program that has asked for the mouse
  gets it; hold shift to reach past one that has.

## Voice

In window mode, click **Voice** or press **Ctrl+Shift+M** (Cmd+Shift+M on macOS).
Click **Start listening**; wait for **Listening** before speaking. The same shortcut
toggles the microphone while the panel is open. Nothing listens at startup.
Closing the panel, pressing Escape, clicking Cancel, or saying **stop listening**
stops capture and cancels any pending interpretation.

**Commands** controls feather. **Dictation** inserts literal text into the selected
agent; **Send + Enter** submits it. Dictation pins the pane and its current process
generation when you open the panel, change modes, or start listening. Switching
focus does not redirect a transcript; switching sessions or restarting that pane
requires selecting the target again.

By default, recognized text stays in an editable transcript until you click Run.
Enable **Hands-free** to execute each completed utterance automatically. In
dictation mode, hands-free inserts text without Enter. Switch to command mode and
say **send** to submit. Say **command mode** or **dictation mode** to switch modes
while listening. These two phrases and **stop listening** are reserved in both modes.
Speech arriving while a command is running is rejected with a repeat instruction;
commands are not silently queued against a changing workspace. Typed commands in
the transcript work even without a microphone or speech provider.

Built-in commands work without an LLM:

| Say | Result |
|---|---|
| “Select window two” / “Select agent claude” | Focus a tile in the active session; duplicate names require a number |
| “Select session two” / “Select session Research” | Switch sessions |
| “New session called API” / “Rename session API” | Create or rename a session |
| “New agent codex” / “Launch claude” | Launch a configured agent |
| “Prompt: fix the tests” | Submit a prompt to the focused pane |
| “Dictate: explain this function” | Insert text without Enter |
| “Mark window” / “Mark all” / “Prompt marked: review this” | Mark panes and prompt them together |
| “Layout grid” / “Split below” / “Balance” / “Zoom” | Arrange tiles |
| “Show changes” / “Show review” / “Show browser” / “Hide sidebar” | Control the workspace panel |
| “Change directory to C:\\work” / “Open browser https://example.com” | Change the launch directory or open a page |
| “Press enter” / “Press tab” / “Press up” / “Interrupt agent” | Send terminal keys; interrupt sends Ctrl+C |
| “Scroll up” / “Scroll down” / “Scroll bottom” | Read terminal output |
| “Close window” / “Restart agent” / “Close session” / “Quit feather” | Manage running panes and sessions |

“Window” here means a feather tile, not a window belonging to another application.
Built-in commands accept one action per utterance. Text after **prompt** or
**dictate** remains literal, including words that look like commands.

### Choose any harness and model

Speech recognition and command interpretation are separate providers. No LLM or
model weights are bundled, and feather does not select a model for you. Add this
section to the config (its path is shown under **Commands & providers**):

```toml
[voice]
controller = ["your-harness", "--model", "{model}"]
model = "your-model-id"
speech_command = []
speech_model = ""
language = "en-US"
```

Replace the executable and arguments with your CLI's actual invocation. A
controller receives instructions plus JSON containing the utterance and workspace
on **stdin**. For a CLI that takes the prompt as an argument, include **{prompt}**
in its argument array. **{model}** and **{language}** also expand within individual
arguments. The same values are available as `FEATHER_VOICE_MODEL` and
`FEATHER_VOICE_LANGUAGE`. Arguments are passed directly, without a shell.
Restart feather after changing providers.

Any harness can be connected directly if it prints its final JSON response to
stdout, or through a small adapter if it emits events or other output. Keep logs
on stderr. The controller is a configured, trusted executable with the same local
permissions as feather; use its planning mode or disable its own tools if you want
it to interpret commands only. Authentication stays with that executable.

The controller must return just one object, for example:

```json
{"actions":[
  {"kind":"session_new","text":"API"},
  {"kind":"launch","value":"codex"},
  {"kind":"prompt","text":"Implement the health endpoint"}
]}
```

That supports requests such as “Create an API session, start a Codex agent, and
ask it to implement the health endpoint.” Agent names come from your configured
agent list. Session numbers are one-based; pane IDs come from the supplied
workspace. Omit `pane` to use the focused pane, including the one just launched.
Provider instructions include the complete action vocabulary, also defined in
`internal/voice/plan.go`. Empty actions report an unrecognized command.

Plans have a 60-second timeout, a 16-action limit, bounded output, and strict JSON
validation. Feather checks all action kinds and simulated targets before applying
a plan. Changed sessions, focus, marks, exits, or pane generations invalidate a
delayed response. A runtime failure stops subsequent actions and reports how many
completed; completed actions are not rolled back. Close and quit actions must be
last. Terminal input uses the existing paste and submit path; an agent's own
startup prompts and permissions still apply.

### Lightweight speech to text

With an empty `speech_command`, Windows uses its installed **System.Speech** engine
and default microphone. This path runs locally, keeps one hidden recognition
process while listening, and does not save or upload audio. It needs an installed
speech recognizer for the chosen language and microphone access. An empty language
uses the first installed recognizer. See Microsoft's
[SpeechRecognitionEngine documentation](https://learn.microsoft.com/en-us/dotnet/api/system.speech.recognition.speechrecognitionengine?view=netframework-4.8.1).

On another platform, or for a different STT model, set `speech_command` to your
adapter's argument array. The adapter owns microphone capture and recognition,
and streams UTF-8 newline-delimited JSON to stdout, flushing after each event:

```json
{"type":"ready"}
{"type":"transcript","text":"select window two"}
```

Emit `ready` within 20 seconds, then only final utterances. Keep diagnostics on stderr and stop when the process
is terminated. The speech command's `{model}` / `FEATHER_VOICE_MODEL` comes from
`speech_model`, independently of the controller model. This contract can wrap a
local Whisper/Vosk recognizer or a service of your choosing. Custom providers
determine their own audio handling; a configured controller receives transcripts
and session/pane metadata, not terminal output or microphone audio.

## Sessions

A session is one tiled workspace: a layout, the panes in it, and a working
directory of its own. `ctrl+b S` opens another, `,` and `.` walk between them,
and the palette lists them by name.

In window mode the Sessions rail stays visible whenever there is room, even
with one session. Each row shows its name, one bar per tile coloured by what
that tile is doing, and how many there are. The rail gives way in a narrow
window. Nothing stops when you switch away — a session you are not looking at
is still running, still filling its scrollback, and still counted in the rail.

In the terminal there is no room for a rail, so the status bar names the
session and says which of how many it is. The keys are the same in both.

## The sidebar

Click **Sidebar** in the top bar to show or hide the right panel, or use
`ctrl+b w`. The button stays visible when the panel is collapsed. It has five
views, and `W` cycles them. Changes, Review, Browser, App, and Activity stay available
across the top of the panel, including while browsing. Focus a tab and use the
arrow keys, Home, or End to switch views. The close button hides the panel
without closing its pages. Opening, closing, and view changes
animate briefly; the system's reduced-motion setting disables the animations.

In window mode, the session rail can collapse to a narrow strip of session
initials. Drag its right edge to resize it, or focus that edge and use the
arrow keys. Its expanded width and collapsed state are remembered locally.

The bottom bar switches between terminals, shows activity and the focused
terminal's dimensions, and offers layout, balance, New agent, and keyboard
shortcut controls. Click the waiting indicator to focus the terminal asking
for attention. Waiting is inferred from a quiet terminal's last output.

**Changes** dedicates the right panel to the workspace's changed files.

*What has been changed.* **Changes** lists the files the agents have touched,
in project priority order, with how far the branch has drifted from its upstream. Nothing
else in the window can tell you this, and after watching an agent work for five
minutes it is the thing you want. It reads `git status` on a background
goroutine, quickly while something is running and rarely while nothing is, and
shows an explanatory empty state outside a repository in window mode.

In window mode, **Changes** also provides native Git controls:

- Click any changed file to open its working tree or staged diff in the
  separate **Review** tab, with line numbers and additions and deletions highlighted. All
  terminals remain visible and interactive while you inspect code.
  Changes retains its file filter and Git controls when you switch tabs.
  Review has an independent search by name or path. Choose another file from
  its full-height file chooser or use the previous/next
  buttons. The picker supports arrow keys, Enter, and Escape. Long lines
  wrap by default, with a Wrap toggle for horizontal scrolling. **Files**
  returns to the changed-file list.
  New files can be reviewed before staging.
- File lists show added and removed lines for the selected version, including
  untracked text files. Binary files are labeled; unavailable counts show a dash.
  Project priority is a path-based heuristic: conflicts, entry points and core,
  application code, configuration, styles, tests, documentation, other assets,
  then generated and vendor files. Paths break ties; modification time does not
  reorder the list while you review it.
- Stage or unstage one file or all changes. A partially staged file appears in
  both groups so the two versions can be reviewed separately.
- Collapse staged and unstaged groups, or sort files by project priority, path,
  or change type. Search opens matching groups; Escape clears the search and
  restores their collapsed state. With a file focused, use Up/Down or Home/End
  to move through the list, then Enter to review it.
- Write a commit message and commit only staged changes. `Ctrl+Enter` submits
  the focused commit field; drafts survive sidebar and session switches.
  The commit area stays visible while the file list scrolls, and you can draft
  a message before staging. The panel shows total added and removed lines;
  an asterisk indicates that some line counts are unavailable.
- Switch or create a branch from the branch button in Changes or the title
  bar. Branch changes require confirmation and never force overwrites.
- Fetch, pull, and push using the branch's existing upstream. Pull requires a
  clean working tree and only permits fast-forward updates. Push never forces
  an update. Configure the remote and upstream in Git before using pull/push.

Git runs outside the terminal input loop, with bounded command time and output.
Errors appear in the panel, and successful operations refresh the file list.
Credential helpers can use existing credentials, but interactive authentication
prompts are disabled; authenticate in your terminal when required. No discard,
hard reset, or force-push controls are exposed.

**New agent** in the bottom bar opens the palette with agents, presets, and
workspace commands.

**Activity** is the log — what opened, what exited, what rang the bell, where a
page went — so the message that just faded out of the status bar is still there.

The **?** button in the bottom bar opens the keymap.

**Browser** contains the running agents' isolated tabs and browser guide. Its
window viewport remains mounted while other sidebar views refresh.

Tiles, Activity and Keys give way when the terminal is too narrow. Opening the
Browser view defaults to 35% of the session width, keeping at least 24 columns
for terminals. Its draggable width is separate from the other sidebar views.
On very narrow screens the browser yields to the terminal. In terminal mode
the browser view shows metadata and helper commands rather than a web viewport.

## The browser

Browser pages live in the sidebar, outside the terminal layout. Each running
agent can open up to eight instances, each with its own isolated browser
context, opened lazily when needed. Switching sidebar tabs does not reload
pages. Closing a browser tab releases its context;
the same agent can reopen it. Agent exit, restart, or close revokes its browser
credential and disposes all its contexts.

Use `ctrl+b b`, the Browser sidebar tab, or the browser command in the palette.
The window shows live screenshots of the actual Chromium target and forwards
pointer, wheel, keyboard and paste events. Drag the sidebar edge to resize it.
Terminal mode shows tab metadata and the same helper instructions.

```sh
feather --gui claude codex browser
feather browser --help
feather browser open https://example.com
feather browser inspect
feather browser click '#submit'
feather browser type '#query' 'search text'
feather browser eval 'document.title'
feather browser screenshot page.png
feather browser new https://example.org
feather browser list
feather browser select t1
feather browser --tab t2 inspect
feather browser close t2
feather browser annotate
feather browser click 3
feather browser notes
feather browser note 120 80 'Adjust this spacing'
feather browser note-update n1 'Use less padding'
feather browser note-delete n1
```

Commands without `--tab` use the agent's current instance. Selecting a chip in
the sidebar only changes what you view; agent `select` and `new` commands change
its default target. A single screenshot stream follows the displayed instance
and pauses when hidden. All instances share one Chromium process.

Use **Annotate** to highlight the element under your pointer, then click it to
add a note. Drag with the pencil to draw a rectangle around any area; dragging
also works in element mode. The editor opens beside the selection. **Ctrl+Enter**
saves and **Escape** cancels. Click a numbered pin to edit or delete its note;
the comment button opens all annotations for that instance.

Notes are available to the agent through `notes` and `inspect`. Element notes
include a CSS selector, tag, visible text, and bounding rectangle; `pick X Y`
returns the same target context without clicking the page. Element outlines
follow scrolling and layout changes, and hide if the selector disappears.
Rectangle and point notes retain their document coordinates and viewport size,
so their outlines hide after a viewport resize. All notes remain tied to their
original URL until deleted or the instance closes. Shadow DOM and embedded
frames are selected as their outer host; draw a rectangle for a smaller area.
`annotate` separately draws numbered element marks for `click N` and `type N`.

Run the helper inside the agent terminal. Feather supplies
`FEATHER_BROWSER_URL`, `FEATHER_BROWSER_TOKEN`, `FEATHER_BROWSER_HELPER` (the
absolute executable), and `FEATHER_BROWSER_GUIDE` (a readable instruction file).
The helper reads credentials automatically; never put tokens in prompts or
URLs. If the executable was renamed, invoke the absolute helper path instead
of `feather`. No agent configuration files are changed. Claude launches receive
an appended instruction; other/custom launchers get the same environment and
helper. The sidebar's page-actions menu includes **Guide**.

`feather browser request JSON` exposes structured scroll, pointer, text, key,
resize and dialog actions; `feather browser guide` prints examples. Selectors
are ordinary CSS. Requests return JSON, and screenshots can be saved to a file.

The browser runs in a temporary profile with private inherited CDP pipes, no
remote debugging TCP port. The loopback helper checks the owner credential,
Host and Origin, caps request sizes/concurrency and expires calls. Each token
controls only its own agent's instances. Web content is never embedded in the app's
origin: no framing proxy, CSP stripping, or disabled browser security.
Navigation accepts HTTP, HTTPS and `about:blank`. Cookies/profile data are
removed at session shutdown. A missing browser produces a visible error and
does not block terminal launch.

The current viewer is a screenshot stream, not video/audio playback. Browser
extensions, downloads, native file pickers and additional popup targets are not
yet exposed. Agents can use ordinary links, forms, DOM inspection and JavaScript
in their owned page. This is process-level ownership, not an operating-system
sandbox between coding agents sharing the same user account.

## The app host

Native desktop applications live in the sidebar under the **App** tab. Agents
can launch programs directly or attach to running windows (such as IDA Pro,
Ghidra, system utilities, or debuggers) without relying on fragile
vision-based "computer use" or coordinate guesswork.

Feather connects to the Windows UI Automation tree, enabling agents to inspect
control hierarchies, click buttons, activate menus, fill inputs, and execute
headless scripts directly from their terminal session.

```sh
feather app launch --overview --text "C:\path\to\app.exe" [args...] # app ID + readable controls
feather app attach "IDA: "          # or attach by PID
feather app list
feather app --app a1 snapshot --overview # buttons/inputs/navigation, including disabled controls
feather app --app a1 snapshot        # full bounded text, including document/list rows
feather app --app a1 snapshot --find "Search" --interactive
feather app --app a1 snapshot --screenshot app.png # text + optional visual evidence
feather app --app a1 fill id:101 "hello" # id: escapes numeric IDs; bare numbers are marks
feather app --app a1 invoke "Apply"  # aliases: read, fill/set, invoke, press
feather app --app a1 flow --text steps.json # locally execute + verify a known sequence
feather app --app a1 expect id:104 "Applied 1: hello" # exact text, no screenshot
feather app --app a1 click "role:Button:Apply" --via input # explicit live-bounds input
feather app select a1
feather app inspect --max 300       # bounded tree, control refs and capabilities
feather app click ref:WORKER:ELEMENT # exact virtual control, even without a HWND
feather app request                 # structured Request JSON from stdin
feather app annotate                # numbered pins in the sidebar
feather app wait "Open" --timeout 20000   # no blind sleeps
feather app click 3
feather app click "OK"
feather app click 412 96 --button right   # coordinate click
feather app get 3                   # read a control's value back
feather app type "SearchQuery" "main"
feather app key "F5"
feather app scroll down 5
feather app exec --shell cmd "analyzeHeadless.exe ..."
feather app screenshot app.png
feather app dock true 800 600         # compatibility mode only
feather app detach a1               # restore the window without closing it
feather app close a1
```
Launch defaults to a private Windows desktop per app. Windows and dialogs stay
off the user's desktop and taskbar; each app has its own pointer. UIA and capture
workers join that desktop, and a Windows job owns the app's child processes.
Recognized Chromium/Electron apps, including GitHub Desktop, get a fresh profile
per isolated launch so their single-instance lock does not block your desktop
app or another Lab instance. Sign-ins and settings in that temporary profile are
removed when the app/session closes; files you save outside it remain. Supply
`--user-data-dir=PATH` explicitly to keep a Lab profile across launches. Use a
dedicated directory: sharing your desktop app's profile can restore the conflict.
This isolates UI only: files, network, clipboard and user permissions remain
shared. Use `feather app launch --mode compatibility PATH [ARGS...]` for apps
that require the normal desktop. Attach uses compatibility mode. Private apps
cannot detach or dock into a native Feather window.

`launch --overview` waits briefly for startup controls and returns a compact
snapshot with the instance; ordinary `launch` still returns just the instance.
Add `--ready "role:Button:Known label"` before the executable to wait for that
control to be enabled before discovery, avoiding transient startup views.
Isolated launches resolve Squirrel updater stubs to a complete installed Electron
runtime so accessibility/rendering flags reach the app. A launcher that exits
without an owned window fails promptly with handoff guidance. Reuse/attach the
intended existing instance for apps that still enforce a shared single-instance
lock. Compatibility launches and attached apps keep their existing profiles.
Private app close gives the app up to two seconds to handle its close message
before job cleanup.
`--text` gives launch and flow the same readable controls as snapshots; omit it
for structured JSON. Successful flow observations and ordinary startup discovery
briefly poll for stable controls. Final verification still uses the task's actual
outcome. CLI `list` keeps inventory compact; use `list --full` when cached control
trees are explicitly needed.

Commands without `--app` target the agent's current instance. App Lab
includes Launch/Attach, a live preview and a searchable native controls panel.
Read, Invoke, Select, Expand, Toggle and Set operate on exact UIA references,
including controls with no window handle or usable screen bounds. Targeted text
writes replace and verify the value. Explicit clicks and untargeted typing in
the preview use window messages and require reading back state to verify them.

Every app window gets a resident compiled UIA worker on an MTA thread. Cached
properties and bounded traversal avoid full-tree scans during inspection.
Workers and sidebar queues are isolated by app; timeout kills a stuck worker
without replaying its action. References detect stale controls and duplicate
names require an explicit reference. Closing a session restores attached windows
and closes apps that session launched.

On Windows, build the worker with `./scripts/build-native.ps1` and ship
the versioned native executable and `bin/feather-native.json` alongside Feather.
`run.bat` builds both. For tests or a
custom package layout, set `FEATHER_NATIVE_HOST` to the compiled worker path or
the directory containing its manifest.
No compiler or PowerShell is used to execute UIA actions at runtime.

Native coverage depends on the app's accessibility provider. Custom canvases and
controls that expose no automation patterns need the app's CLI, API or scripting
interface. A captured image does not provide native semantics. The
[app skill](.agents/skills/feather-app/SKILL.md) explains targeting and verification.

Similar to the browser helper, Feather exposes `FEATHER_APP_URL`,
`FEATHER_APP_TOKEN`, `FEATHER_APP_HELPER`, and `FEATHER_APP_GUIDE` to agent
panes. Credentials and tokens are managed per agent and revoked upon session
shutdown or agent restart.


## Working directories

In the Tiles sidebar choose **Workspace directory** for future launches, or
**Restart here** to stop and restart the focused process in another directory.
The latter has a clearly labelled confirmation button. In either frontend,
`ctrl+b d` edits the workspace and `ctrl+b D` edits the focused agent's restart
directory; Enter validates it, and `y` confirms a restart. Escape cancels.

Absolute paths, paths relative to the selected workspace, and `~` are accepted.
The precedence is explicit launch directory, configured `agent.dir`, then
workspace directory. Configured relative paths resolve against the workspace.
Missing paths and files are rejected before stopping the old process. Feather
does not type `cd` into a coding agent. A restart begins a fresh process and
browser credential; old output/exit events cannot affect the replacement.

Both frontends use the same terminal foreground, background, cursor and ANSI
palette. Per-agent headers, directory information and controls share the same
session state. Explicit application colours and third-party CLI layouts remain
under those applications' control.

## Window design

The desktop shell uses roomy terminal headers, a Sessions rail, and the same
Tiles, Browser, Activity and Keys sidebar views. Each tile's menu holds mark,
split, zoom, restart and close actions; arrow keys navigate it and Escape
returns focus to its button.

Inter handles interface labels and controls. JetBrains Mono handles terminal
output, paths, shortcuts and timestamps. Both fonts are bundled for offline
use, and terminal cells are measured after the configured font loads.

Short fades and subtle movement accompany menus, prompts and new tiles. Live
terminal output and resizing stay immediate. Reduced-motion preferences disable
decorative movement and cursor blinking.

## Configure

The palette (`ctrl+b p`) also carries *getting started*, *write a starter
config*, and everything else, so nothing here is a dead end.

`feather init` writes a commented starter config to your platform's config
directory (`%AppData%\feather\config.toml` on Windows, `~/.config/feather/` on
Linux, `~/Library/Application Support/feather/` on macOS). Everything in it is
optional. Point `FEATHER_CONFIG` somewhere else to override the location.

```toml
leader = "ctrl+b"
gap = 1                 # cells of space between tiles
border = "rounded"      # rounded | plain | thick | none
scrollback = 5000

[sidebar]
open = true
width = 50              # columns

[browser]
home = ""               # empty opens a blank start page
tint = "#a78bfa"
bookmarks = ["http://localhost:3000", "https://pkg.go.dev"]

[[agent]]
name = "api"
cmd = ["claude", "--resume"]
dir = "~/src/api"
icon = "✳"
key = "1"
env = { CLAUDE_CODE_MAX_OUTPUT_TOKENS = "8192" }

[[preset]]
name = "cockpit"
layout = "main-stack"
panes = ["claude", "shell", "shell"]
```

Anything runnable can be an agent. Redefining a built-in one (`claude`, `codex`,
`opencode`, `gemini`, `aider`, `shell`) replaces it rather than adding a
duplicate. A broken config never costs you a session: feather falls back to the
defaults and says so in the status bar.

## How it fits together

```
cmd/feather        the command line
internal/tiling    the layout tree — splits, weights, geometry, moves
internal/config    TOML, agents, presets, theme
internal/core      panes (a pty, or a page), the sessions, the keymap, the sidebar
internal/proc      the process table, for the tree under each pane
internal/browse    addresses, and the proxy that makes a page frameable
internal/tui       draws a session into a terminal
internal/gui       draws a session into a window
```

`internal/core` holds all the behaviour and knows nothing about drawing. Both
frontends feed it the same key events and render what comes back, so the two
modes cannot drift apart: one keymap, one layout engine, one command palette,
one list of sessions.

A window holds a `core.Sessions`: several `core.Session`s and the index of the
one on screen. Pane identifiers are unique across all of them, because exits
arrive on a notifier they share and an ambiguous one would kill the wrong pane.
Resizing sizes every session, not only the visible one — the others are still
running programs that would be startled to find the window a different shape.

In window mode the page draws and nothing else. Every keystroke goes to Go
untouched, is routed by the same session code the terminal uses, and comes back
as bytes for the terminals to display. The geometry goes out before the bytes
do: a resize makes the pty redraw its whole screen, and a redraw applied at the
old width would cost the pane most of its history.

Two things there are more than drawing, and both are the same exception: a
sidebar browser viewport, and the pointer gestures over the tiles. Neither can be
expressed in cells, so the page measures them in pixels and reports what it
found — which tile was dropped on which edge, where a divider was dragged to.
The decision is still Go's every time.

Each pane owns a pseudo-terminal and a VT emulator. Keys are encoded against the
emulator's *own* current modes — application cursor keys, bracketed paste, mouse
reporting — so a program running inside feather cannot tell it is not running
alone.

## Test

```bash
go test -race ./...
```

For live browser checks of the window UI, run this from PowerShell:

```powershell
$env:FEATHER_PREVIEW_ADDR = '127.0.0.1:47833'
go test ./internal/gui -run '^TestBrowserPreview$' -count=1 -timeout 1h -v
```

Open the printed loopback URL. This uses the real session, terminal and browser
code with a local test transport. Each connection starts a separate preview
session; reloading stops its processes and starts a fresh shell. Frontend edits
appear after reload. Rebuild the test server for Go changes. The native app and
its sessions are unaffected.

`FEATHER_PREVIEW_AGENTS` optionally selects space-separated configured agents.
`FEATHER_PREVIEW_WORKSPACE` selects a working directory; use a disposable Git
repository when checking staging, commits, branches, or remote operations.
The preview is skipped during ordinary tests and is not included in the app.

The tests spawn real processes on real pseudo-terminals and assert on what ends
up on screen, so they cover the parts that are easy to get subtly wrong: key
encoding, resize, scrollback, and the layout engine under sizes far too small to
fit anything. Session tests cover unique pane identifiers, exit routing, closing
the last session, and the rail giving way when the tiles need the room. Real Chrome tests use local fixtures to exercise owner isolation,
navigation, inspection, click/type, screenshots, authentication, revocation,
timeouts and tab lifecycle. Directory tests cover validation, precedence,
cancellation and restart generations. Frontend tests include syntax and
selection stability under background frame updates.

## Licence

MIT. Bundles [xterm.js](https://xtermjs.org) (MIT) for window mode.
