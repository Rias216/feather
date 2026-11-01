# App Lab MCP

New Codex, AGY and OpenCode panes launched by Feather connect the `feather_app` MCP
server automatically. Ask the agent to use App Lab; no shell setup is needed.
Restart Feather after upgrading, then open new agent panes so they inherit the
current connection. Apps appear automatically in the read-only App sidebar.

The server exposes one typed tool, `app`. This keeps discovery small in clients
that load each tool schema separately. It controls the same Windows UI Automation,
private desktops and checked flows used by the CLI, with live sidebar previews.

```javascript
app({action: "launch", path: "example.exe"})
// Use the returned app ID and actual observed selectors in subsequent calls.
app({action: "flow", app: "a1", steps: [
  {action: "fill", target: "id:101", text: "hello"},
  {action: "expect", target: "role:Button:Apply", property: "enabled", text: "true"},
  {action: "invoke", target: "role:Button:Apply"},
  {action: "expect", target: "id:104", text: "Applied: hello"}
]})
```

These are example labels, not selectors to assume in a real app. MCP clients
send tool arguments as objects; JavaScript syntax above illustrates the calls.

| Action | Arguments and result |
| --- | --- |
| `list` | This connection's apps, IDs, active app and lifecycle state |
| `launch` | `path`, optional `args`, `mode`, `ready`; returns app ID and native controls |
| `snapshot` | `app`, optional `query`, `overview`, `maxElements`; fresh native text |
| `flow` | `app`, 1–32 `steps`; checked sequence with partial results on failure |
| `stroke` | `app`, native `points:[[x,y],...]`; complete drag, or `stamp:true` for brush clicks; also a flow step |
| `read`, `fill`, `invoke`, `press`, `expect`, `focus` | `app`, `target` and action arguments; same operations as flow steps |
| `type`, `click`, `scroll`, `move` | Explicit window input; target or native client coordinates as appropriate |
| `pointer` | `phase`: down/move/up/cancel plus native x/y/button; persistent drag without global pointer movement |
| `resize` | Native client `width`/`height` between 64 and 4096 |
| `screenshot` | Optional `maxWidth`; returns an MCP image and native dimensions directly |
| `files` | `app`, optional relative `path`; discovers private files |
| `import` | Explicit host `path`, optional relative `destination`; returns private `path`, absolute `appPath`, bytes and SHA-256 |
| `export` | Relative private `path`, explicit host `destination`; returns saved host path, bytes and SHA-256 |
| `close`, `cancel-close` | Graceful lifecycle controls; save dialogs keep the app managed |

`launch` and `flow` include compact controls by default. Flows default to an
overview of navigation, buttons and inputs, including disabled controls. Use
`overview:false` to include status text and document rows. `snapshot` includes
those by default. Controls provide one unambiguous selector, their value,
enabled/offscreen state and available patterns. Filtered snapshots consider the
whole scanned tree when deciding whether an ID or role/name is unique.

An observed empty value is rendered as `value=""`; an unavailable value stays
omitted. Value controls also expose `read-only` when the provider reports it.
Both properties come from the existing cached UIA inspection. `fill` already
verifies its write, so no separate pre-read or read-back is needed.

Use `id:ID` or `role:TYPE:NAME` across control replacement. Duplicate names use
fresh `ref:WORKER:ELEMENT` selectors. Refs and marks expire. `fill` replaces
and verifies text; `invoke` uses the current enabled control's bounds. Explicit
`via:"native"` invokes its UIA pattern, useful for virtual/offscreen controls
or controls without usable bounds. There is no automatic fallback or replay.
The CLI keeps its existing native-invoke default.

For a supplied executable, launch directly. Batch the known controls and any
enabled guard into one flow, then use the returned outcome. Reuse a generated
file path directly in `export`; `files` is useful when that path is unknown.
Transfers compute SHA-256 during the existing copy, using its bounded buffer.
Combine that receipt with actual UI/task evidence and stop once the result is
proven. The MCP skill keeps CLI fallback instructions in a linked reference so
routine MCP tasks load less text.

`expect` reads until exact value/name/enabled matches, with `timeoutMs` up to
10000. A stopped flow is an MCP tool error **with** its step results, completed
and remaining counts, and fresh controls. A failed write may have taken effect.
Resume only unfinished work. Optional `window` binds input to an observed root
window; replacement windows reject stale input. Application state, saved files
or the actual task result establish success; a returned click does not.

Screenshots are MCP image content with native dimension metadata; the client
chooses how to display or store the image. The server requires no output path.
Image width defaults to 1600, capped at 2048. Coordinate
input always uses the accompanying **native** dimensions, even when the returned
image is smaller.

`launch`, `flow`, snapshots and input calls can include `capture:true` to return
an image in the same MCP response. A flow with `observe:false,capture:true`
returns pixels without an extra control-tree scan or model turn. `landmarks:true`
adds optional large uniform-color rectangle candidates from the actual capture;
these are geometric hints, never semantic/clickable controls. `geometry:true`
includes native bounds in compact snapshots. Cursor metadata is app-local and
is omitted when the last input belongs to a different modal surface.

`fill` accepts `commit:"Enter"` or `"Tab"` to focus and commit that same field
after text verification. `appFile:"relative-file"` can replace `text` in file-path
edits: it resolves to the app's absolute private data path without creating a file.
These options also work in flows. A commit key is delivery evidence; check the
application result. See [generic interaction validation](app-lab-generic-interaction.md).

## Other MCP clients

Run `feather app mcp` over stdio inside the intended Feather pane, inheriting
`FEATHER_APP_URL` and `FEATHER_APP_TOKEN`. A typical client configuration is:

```json
{
  "mcpServers": {
    "feather_app": {
      "command": "C:\\path\\to\\feather\\bin\\feather.exe",
      "args": ["app", "mcp"]
    }
  }
}
```

Use an absolute executable path. The entry contains no credentials. The helper
must inherit the intended pane's environment; it never searches other agents'
saved connections. Startup verifies that the inherited connection is live and
authenticated before advertising tools. Missing or stale connections fail with
a clear startup error. `feather mcp` also selects
this interface when an app connection is inherited without a controller connection.
The separate voice controller interface keeps its existing workspace tools.

Codex gets a launch-only `mcp_servers.feather_app` override that forwards the
pane's connection through `env_vars`; credentials never appear in arguments or
configuration files. `--no-daemon` prevents a shared Codex background server from
retaining another launch's environment. App Lab is a required MCP server for
these panes, so a disconnected helper cannot silently disappear from the initial
tool catalog. User models, profiles and other MCP entries are preserved;
management commands and explicit `--remote` connections are left unchanged.
This uses Codex's documented [MCP environment forwarding and startup requirements](https://learn.chatgpt.com/docs/extend/mcp?surface=cli).

AGY registration merges only the managed `feather_app` entry into
`~/.gemini/config/mcp_config.json`, preserving other servers and settings.
OpenCode merges its server into the process's `OPENCODE_CONFIG_CONTENT`,
preserving user model, permissions and other MCP entries. No project files or
global OpenCode configuration are written. OpenCode 2 runs with `--standalone`
to avoid sharing another pane's retained environment. An explicitly supplied
`--server` is respected and is not reconfigured. These runtime overrides use
[OpenCode's documented config precedence](https://opencode.ai/docs/config/#precedence-order).

For a client that already supports authenticated HTTP, the same owner connection
serves `FEATHER_APP_URL/mcp` with `Authorization: Bearer FEATHER_APP_TOKEN`.
It uses stateless [Streamable HTTP with JSON replies](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports#streamable-http):
POST requests, 202 for notifications, and 405 for an unused GET event stream.
Local Host and Origin checks and owner authentication apply before dispatch.
Do not put the token in prompts, shared config or repository files.

Stdio supports concurrent tool calls and cancellation; a slow app does not block
another app's call. Each action still uses the existing owner and per-app locks,
and flows stop at window changes. Revoking a pane's connection closes its owned
apps. Launch starts a separate Windows process on a private desktop with a
fresh profile and regular file/network permissions. Chromium apps share the
Windows clipboard for renderer sandbox compatibility; other apps block access.
Launch metadata reports `isolation.clipboard`. Agent credentials are omitted
from the environment. App scripts use
the same private desktop and normal Windows permissions. `files`, `import` and
`export` provide explicit file exchange; `package` copies adjacent dependencies
into the disposable installation. Isolated is the only launch mode. Existing
desktop windows cannot be attached, detached or docked onto the host. App Lab is
a read-only live viewer; agents handle controls, files and lifecycle. See
[private workspace validation](app-lab-isolation.md).

## Validation

See [the 31 October agent evaluation](app-lab-model-evaluation.md) for the
31 October AGY results, OpenCode free-tier quota failures, independent file/UI
verification and reproduction commands. [Earlier agent validation](app-lab-agent-validation.md)
records earlier GitHub Desktop experiments. Those historical runs used different
permissions; the private workspace document describes the current behavior.
