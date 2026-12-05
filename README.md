<p align="center">
  <img src="internal/gui/assets/icon.png" width="72" height="72" alt="">
</p>
<h1 align="center">Feather</h1>
<p align="center"><strong>A tiled workspace for coding agents, shells, and dev servers.</strong></p>
<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#what-you-can-do">What you can do</a> ·
  <a href="#keyboard-shortcuts">Keyboard shortcuts</a> ·
  <a href="#configuration">Configuration</a>
</p>

Feather runs the coding CLIs you already use side by side in a desktop window or in your terminal. Keep an agent working while you run tests in another pane, send the same prompt to several agents, or switch between project sessions while their processes keep running. The desktop workspace puts Git review, a shared browser preview, and live Windows app previews beside the terminals.

## Quick start

Use Git to clone the project. The Windows build uses **Go 1.26.5 or later**, Windows PowerShell, and the .NET Framework C# compiler. Desktop mode uses the WebView2 Runtime. Install and sign in to any coding CLI you want to use, then make sure its command is on your `PATH`. You can start with a shell if you haven't set up an agent yet.

```powershell
git clone https://github.com/Rias216/feather.git
Set-Location feather
.\run.bat
```

`run.bat` builds Feather into `bin\feather.exe` and opens the desktop workspace. You can also double-click it in File Explorer. Open **New agent** to launch a CLI, a shell, or a preset.

After building, use the executable from the project directory you want your panes to start in.

```powershell
$feather = (Resolve-Path .\bin\feather.exe).Path
Set-Location 'C:\path\to\your-project'
& $feather --gui claude codex
```

| Command | What it does |
| --- | --- |
| `& $feather --tui -l grid claude codex shell` | Two agents and a shell in a grid inside your current terminal |
| `& $feather --gui run cockpit` | The built-in preset with Claude Code and two shells |
| `& $feather --gui codex browser` | Codex with its sidebar browser open |
| `& $feather -- npm run dev` | One terminal pane running your dev server |
| `& $feather ls` | The configured agents and presets, with missing commands flagged |

Built-in agent entries include Claude Code, Codex, OpenCode, Gemini CLI, and Aider. Use `--layout` to choose `columns`, `rows`, `grid`, or `main-stack`. Use `--help` for the full command reference.

## What you can do

### Compare agents on the same task

Open two agents side by side and mark their panes. Press the leader key, then **Enter**, to send one prompt to both. For example, ask each agent to read the same failing test and propose a fix before assigning the edit. Split or resize panes as you work, zoom in on an answer, and use **Overview** in desktop mode to jump straight to a pane in another session.

### Review and commit changes beside your terminals

Open **Git** in the sidebar to see working-tree changes and browse file diffs. Stage a whole file or individual hunks, inspect commit history and stashes, and commit or push from the workspace. With a GitHub remote, the same panel shows issues, pull requests, and checks. For private repositories, Feather can use existing GitHub CLI or Git credentials.

<details>
<summary>See the Git workspace</summary>

![Feather Git workspace with changed files, an inline diff, and staging controls](docs/git-workspace.jpg)

</details>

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
