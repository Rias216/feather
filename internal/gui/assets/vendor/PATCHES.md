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
