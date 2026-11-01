---
name: feather-app
description: >-
  Operate Windows desktop applications in Feather App Lab through native UI
  Automation, compact text snapshots and checked action flows. Use when
  FEATHER_APP_URL is set or the user requests Feather App Lab.
---

# Feather App Lab

When `feather_app` MCP is connected, use its `app` tool. The schema and server
instructions describe its arguments; no shell setup or CLI guide is needed.
Read client-provided schema/instruction paths directly when needed. Do not list
MCP folders in a terminal or probe host configuration during an MCP workflow.
Once the outcome is proven, report it in one to three sentences with the saved
output path and key evidence. Skip the action recap and full hash listing.

For a supplied executable, `action:launch` returns the app ID and controls.
Use `list` when you need to find an existing app. Continue from returned controls.
`value=""` means observed empty; `fill` replaces and verifies without a pre-read
or separate read-back. Use observed `id:ID` / `role:TYPE:NAME` selectors; refs expire.
For fields requiring Enter/Tab, use `fill` with `commit:"Enter"` or `"Tab"` so
the key reaches that same field. In file-path edits, `appFile:"relative-name"`
resolves the private app path and verifies it without manual absolute-path copying.

Batch a known sequence in **one flow**: fills, readiness `expect`, invokes, and
an outcome `expect` or `read`. A disabled next button can be awaited in that batch
with `property:"enabled"`, `text:"true"`, `timeoutMs:10000`. No sleeps are needed.
When the next state is unknown, end with `observe:true`; use `overview:false`
for status/rows. Continue from those controls without another snapshot.

For drawing canvases, use `snapshot` with `geometry:true` to obtain native client
bounds. `stroke` with `points:[[x,y],...]` delivers one complete press/path/release;
two points make a drag. Batch tool choices and multiple strokes in one `flow`
with `observe:false,capture:true` to check pixels in that same response. Launch
can also use `capture:true,landmarks:true` for controls plus initial region hints.
Coordinates use native pixels,
even if the screenshot is scaled. Screenshot metadata includes the app-local
cursor. Do not use shell/Python or other tools to analyze these images.
For brushes that ignore held synthetic drags, `stamp:true` uses overlapping
native clicks along the same path. Set the brush width in the app first;
`spacing:4` suits an 8-pixel brush. Use observed controls and geometry rather than
app-specific pixel constants. See [generic canvas workflow](references/canvas.md).

Reuse an observed output path directly for `export`. `files` discovers unknown
paths. `import` returns a relative `path` and absolute `appPath` for file fields.
`export` returns the saved path, bytes and SHA-256; combine it with actual UI
outcome evidence. Stop once that proves completion; avoid repeating final checks.
A returned click alone is not proof. Request `screenshot` only when pixels help.

A stopped flow never replays actions. Inspect its completed/failed/skipped steps
and fresh controls; resume only unfinished work. A failed write may have happened.
If a launched app opens but its document crashes or startup stalls, use
`diagnostics` on that app before trying another launch or speculative flags.

Launch starts a separate process on a private desktop with a fresh profile.
Apps retain regular Windows file/network permissions. Agent credentials are
not inherited. Chromium apps share the Windows clipboard to keep their renderer
sandbox working; other apps block host clipboard access. Check the returned
`isolation.clipboard` flag. Import/export chosen files
explicitly; export before close because private data is disposable.
A failed launch never authorizes adopting an existing desktop process. Never
terminate unrelated apps or access another owner's session. Isolated is the only launch mode; existing
desktop windows cannot be attached. App Lab is a read-only visualization tab.
Agents handle all app control and file exchange through the app tool.

If MCP is unavailable, read [CLI fallback](references/cli.md).
For provider limitations, handoff or gestures, read [native details](references/native-details.md).
