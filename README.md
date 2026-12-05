<p align="center">
  <img src="internal/gui/assets/icon.png" width="72" height="72" alt="">
</p>
<h1 align="center">Feather</h1>
<p align="center"><strong>A tiled workspace for coding agents, shells, and dev servers.</strong></p>
<p align="center">
  <a href="#feather-in-action">Feather in action</a> ·
  <a href="#themes">Themes</a> ·
  <a href="#what-you-can-do">What you can do</a> ·
  <a href="#quick-start">Quick start</a>
</p>

Run the coding CLIs you already use side by side. Keep an agent working while you run tests, review its diff, or check the result in a browser or Windows app. Switch between project sessions while their processes keep running.

## Feather in action

[![Feather Overview showing two sessions with terminal previews, zoom controls, and a minimap](docs/overview.jpg)](docs/overview.jpg)

**Overview** gives you a zoomable view of every open session. Select any tile to jump directly to it.

| Git | Browser |
| --- | --- |
| [![Git review showing an inline diff and controls for staging individual hunks beside a terminal](docs/git-workspace.jpg)](docs/git-workspace.jpg) | [![Browser sidebar displaying a local test page with its annotation toolbar](docs/browser.jpg)](docs/browser.jpg) |
| Read a diff and stage the hunks you want to commit. | Preview a local page and leave feedback directly on it. |

| App Lab | Command palette |
| --- | --- |
| [![App Lab streaming a private Windows desktop with preview and resolution controls](docs/app-lab.jpg)](docs/app-lab.jpg) | [![Command palette listing coding agents, browser bookmarks, and session commands](docs/command-palette.jpg)](docs/command-palette.jpg) |
| Watch and interact with a private Windows desktop from the sidebar. | Open agents, pages, layouts, and workspace actions from one search. |

## Themes

Open **Settings → Appearance** to switch between Carbon, Paper dark, Paper, Slate, or the palette from your configuration file. Set accent colors and choose a terminal background for the entire workspace, a session, or a single pane.

| Slate | Paper |
| --- | --- |
| [![Appearance settings in the Slate theme with its blue-gray palette selected](docs/theme-slate.jpg)](docs/theme-slate.jpg) | [![Appearance settings in the Paper theme with its warm off-white palette selected](docs/theme-paper.jpg)](docs/theme-paper.jpg) |

## What you can do

### Compare agents on the same task

Open two agents side by side and mark their panes. Press the leader key, then **Enter**, to send one prompt to both. For example, ask each agent to read the same failing test and propose a fix before assigning the edit. Split or resize panes as you work, zoom in on an answer, and use **Overview** in desktop mode to jump straight to a pane in another session.

### Review and commit changes beside your terminals

Open **Git** in the sidebar to see working-tree changes and browse file diffs. Stage a whole file or individual hunks, inspect commit history and stashes, and commit or push from the workspace. With a GitHub remote, the same panel shows issues, pull requests, and checks. For private repositories, Feather can use existing GitHub CLI or Git credentials.

### Give agents feedback directly on a web page

Open your app in the agent's **Browser** sidebar and use **Annotate** to attach a note to an element, or the pencil to mark an area. The agent can read the notes, inspect visible page content, and interact with numbered controls. Browser instances use temporary profiles separate from your everyday browser and require Chrome, Chromium, or Edge.

Run these commands from a Feather pane, which inherits the connection to its browser.

```text
feather browser open http://localhost:3000
feather browser notes
feather browser inspect
```

### Test Windows apps in App Lab

Launch a Windows executable in a private desktop and follow its live preview in **App Lab**. Agents can inspect the Windows UI Automation tree, act on named controls, check expected results, and capture screenshots. Use a saved desktop session to run multiple apps together and reopen it later with its files and profiles.

From a Feather pane, replace the example path with the executable you want to test, then use the returned app ID to inspect its current controls.

```text
feather app launch --overview --text "C:\path\to\your-app.exe"
feather app --app APP_ID snapshot --overview
```

Use `feather app guide` for checked flows, screenshots, saved desktops, and file exchange. Feather configures the App Lab MCP server for supported agent launches. A compatible client can also start `feather app mcp` over stdio with the pane's inherited App Lab connection.

### Voice

Open the microphone panel with **Ctrl+Shift+M**. Use **Commands** for requests such as “select window two,” or **Dictation** to draft a prompt for the focused pane and review it before sending. In **Settings → Voice controller**, choose OpenCode, Codex, Claude, or a custom controller. Moonshine can handle speech recognition locally on Windows x64. The controller you select interprets workspace commands.

Custom controllers receive instructions followed by a JSON object with `text` and `workspace` fields on standard input. They return an object such as `{"actions":[]}` on standard output. The live workspace MCP bridge is available to controllers with the inherited workspace connection through `feather mcp`. See the [starter configuration](internal/config/default.toml).

## Keyboard shortcuts

Press and release the leader chord, **Ctrl+B** by default, then press the listed key. Uppercase keys use **Shift**.

| After the leader | Action |
| --- | --- |
| <kbd>p</kbd> | Open the command palette |
| <kbd>?</kbd> | Show the full keymap |
| <kbd>m</kbd> / <kbd>M</kbd> | Mark the current pane or toggle marking all panes |
| <kbd>Enter</kbd> | Open the shared prompt for marked panes |
| <kbd>Space</kbd> / <kbd>z</kbd> | Cycle layouts or zoom the focused pane |
| <kbd>S</kbd> / <kbd>.</kbd> | Create a session or switch to the next one |
| <kbd>w</kbd> / <kbd>b</kbd> | Toggle the sidebar or open the focused pane's browser |

## Configuration

Run `& $feather init` to create a starter TOML file at `%APPDATA%\feather\config.toml`, or set `FEATHER_CONFIG` to use a different file. You can define custom commands, working directories, environment variables, and named layouts. The same file controls the leader key, theme, scrollback, and browser bookmarks. See the [annotated defaults](internal/config/default.toml).

For example, add a preset that launches Codex beside your project's dev server.

```toml
[[agent]]
name = "dev"
cmd = ["npm", "run", "dev"]

[[preset]]
name = "web-dev"
layout = "columns"
panes = ["codex", "dev"]
```

Open it from the project directory with `& $feather --gui run web-dev`.

## Quick start

On Windows, build with **Go 1.26.5 or later**, Windows PowerShell, and the .NET Framework C# compiler. Desktop mode uses the WebView2 Runtime.

```powershell
git clone https://github.com/Rias216/feather.git
Set-Location feather
.\run.bat
```

`run.bat` builds `bin\feather.exe` and opens the desktop workspace. Choose **New agent** to launch a shell or any installed coding CLI on your `PATH`.

<details>
<summary>Launch a specific project or layout from the CLI</summary>

From the Feather checkout, resolve the executable and switch to the project where the panes should start.

```powershell
$feather = (Resolve-Path .\bin\feather.exe).Path
Set-Location 'C:\path\to\your-project'
& $feather --gui claude codex
```

| Command | What it does |
| --- | --- |
| `& $feather --tui -l grid claude codex shell` | Opens two agents and a shell in a grid inside your current terminal |
| `& $feather --gui run cockpit` | Opens the built-in preset with Claude Code and two shells |
| `& $feather --gui codex browser` | Opens Codex and its sidebar browser |
| `& $feather -- npm run dev` | Runs your dev server in one terminal pane |
| `& $feather ls` | Lists configured agents and presets and flags missing commands |

Built-in agent entries include Claude Code, Codex, OpenCode, Gemini CLI, and Aider. Use `--layout` to choose `columns`, `rows`, `grid`, or `main-stack`. Use `--help` for the full command reference.

</details>
