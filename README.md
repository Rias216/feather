<p align="center">
  <img src="internal/gui/assets/icon.png" width="72" height="72" alt="">
</p>
<h1 align="center">Feather</h1>
<p align="center"><strong>A tiled workspace for coding agents.</strong></p>

Run Codex, Claude Code, OpenCode, Gemini CLI, Aider, and your own commands in one workspace. Keep a dev server running, compare agents on the same task, and inspect what changed beside the terminal where it happened.

![Feather in the Paper theme, with Codex beside a commit, its changed files, and a Go diff](docs/screenshots/review.webp)

The **Git** sidebar shows working changes, commit history, and file diffs. Stage a file or individual hunks, commit, or push while your terminals keep running. Connect a GitHub remote to see issues, pull requests, and checks.

## Run agents side by side

Give each agent its own pane, or mark several panes to send them the same prompt. For example, ask two agents to investigate a failing test, compare their findings, and keep a shell open to run the fix. In **Overview**, select any tile to jump straight to its session.

![Overview in the Slate theme with four panes across two sessions, including Codex and OpenCode](docs/screenshots/overview.webp)

## Point to what should change

Open a local build or a reference page in the **Browser** sidebar. Use **Annotate** to attach feedback to an element or draw a region. The agent can read the note, inspect the page, and act on its controls in the same browser instance.

![A browser annotation pinned to the Get Started button on go.dev beside a Codex terminal](docs/screenshots/browser.webp)

## Test Windows apps in App Lab

Launch an executable on a private desktop and follow its live preview in Feather. Agents can inspect Windows UI Automation controls, operate them by name, and run flows that check expected results. A saved desktop keeps its files and app profiles for the next session. Run `feather app guide` from a Feather pane for examples and MCP setup.

![Feather App Lab desktop with Sona Home and the built-in text editor open side by side](docs/screenshots/app-lab.webp)

## Set up the way you work

- **Layouts and shortcuts** · Use columns, rows, a grid, or a main pane with a stack. Press and release **Ctrl+B**, then **p** for the command palette or **?** for the full keymap. Mark panes with **Ctrl+B**, then **m**, and open the shared prompt with **Ctrl+B**, then **Enter**.
- **Appearance** · Switch themes in **Settings → Appearance**. Use **Paper** for the warm light palette shown above or **Slate** for blue-gray. Background images and effects can apply to the entire workspace, one session, or one pane.
- **Voice** · Press **Ctrl+Shift+M** to open the voice panel. Dictate a prompt or issue a workspace command with OpenCode, Codex, Claude, or a custom controller. Moonshine handles speech recognition locally on Windows x64.
- **Configuration** · Run `feather init` to create a TOML file at `%APPDATA%\feather\config.toml`, or set `FEATHER_CONFIG` to choose another path. Define your own agent commands, working directories, environment variables, and launch presets. [Annotated defaults](internal/config/default.toml)

<details>
<summary>Voice controller protocol</summary>

A custom controller receives instructions followed by a JSON object with `text` and `workspace` fields on standard input. It returns an object such as `{"actions":[]}` on standard output. Controllers with the inherited workspace connection can use `feather mcp` to access the live workspace over stdio.

</details>

## Quick start

The Windows build uses **Go 1.26.5 or later**, Windows PowerShell, and the .NET Framework C# compiler. Desktop mode uses the WebView2 Runtime. The sidebar browser needs Chrome, Chromium, or Edge.

```powershell
git clone https://github.com/Rias216/feather.git
Set-Location feather
.\run.bat
```

Choose **New agent** to open a shell or a coding CLI installed on your `PATH`.

<details>
<summary>Launch from the command line</summary>

From the Feather checkout, locate the built executable and switch to your project.

```powershell
$feather = (Resolve-Path .\bin\feather.exe).Path
Set-Location 'C:\path\to\your-project'
& $feather --gui claude codex
```

| Command | What it does |
| --- | --- |
| `& $feather --tui -l grid claude codex shell` | Opens two agents and a shell in your current terminal |
| `& $feather --gui run cockpit` | Opens the built-in Claude Code and two-shell layout |
| `& $feather --gui codex browser` | Opens Codex and its sidebar browser |
| `& $feather -- npm run dev` | Runs your dev server in one pane |
| `& $feather ls` | Lists agents and presets and flags missing commands |

Use `--help` for the full CLI reference. From a Feather pane, run `feather browser guide` for browser commands and `feather app guide` for App Lab.

</details>
