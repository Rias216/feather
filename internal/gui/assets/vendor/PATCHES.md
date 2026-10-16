# Local xterm changes

The bundled `xterm.js` retains its existing license in `LICENSE-xterm`.

Two additions fix scrollbar dimensions after a terminal is resized while its
session is hidden:

- `RenderService._handleIntersectionChange` calls `_fireOnCanvasResize` after
  flushing a paused renderer resize.
- `Viewport` subscribes to `RenderService.onDimensionsChange` and queues a sync.

Without both notifications, the DOM renderer acquires the new terminal height
on reveal while the scrollbar retains its old height and clamps the live view.
The application restores its authoritative scroll offset after that render and
sync, including a nonzero scrollback offset.

Every revealed terminal, including the off-screen metrics probe, loads the
bundled `@xterm/addon-canvas` 0.7.0 renderer. Unvisited sessions keep their parser
and buffer without opening the DOM or loading a renderer until first reveal.
The renderer's custom glyph drawing keeps box lines
continuous and paints cell backgrounds without DOM span seams at fractional
browser scales. `LICENSE-xterm` covers the core and the renderer addon.

The regression at `internal/gui/testdata/frontend_runtime.cjs` runs through
`go test ./internal/gui -run TestFrontendRuntime` from the repository root. It
executes the bundled render service, viewport, and scroll model with a stub DOM
shell. Recheck these changes when replacing the vendor bundle. The application
was also verified in the in-app browser across hidden session resizes.

The canvas addon also batches foreground clipping by painted row. Its
`BaseRenderLayer._drawChars` accepts an optional `{row: -1}` clip state.
`TextRenderLayer._drawForeground` passes that state through its ordered cell
walk, changing the clip only when a nonempty glyph enters another row, and
restores the last saved context in `finally`. Blank rows do not create clips.
Other callers, including cursor drawing, retain the original per-glyph
save/clip/restore path. Glyph atlas lookup, color resolution, draw order and
source/destination rectangles are unchanged.

`scripts/test-terminal-canvas.cjs` compares all RGBA canvas layers against an
original addon in a real browser. Its 64 scenes cover display scales 1, 1.25,
1.5 and 2; fractional spacing and glyph rescaling; Unicode and combining text;
box glyphs, selections, decorations, cursors, partial writes, resize, scrollback
and theme changes. Run with both default GPU settings and `--gpu disabled`.
`scripts/benchmark-workflow.cjs` builds disposable profiling copies and measures
the actual Windows WebView2, Wails, Go and ConPTY input/output path. See
`docs/performance.md` for commands, evidence and measurement limits. Recheck
this patch when upgrading the addon.
