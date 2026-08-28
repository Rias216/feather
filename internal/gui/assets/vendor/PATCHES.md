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

The regression at `internal/gui/testdata/frontend_runtime.cjs` runs through
`go test ./internal/gui -run TestFrontendRuntime` from the repository root. It
executes the bundled render service, viewport, and scroll model with a stub DOM
shell. Recheck these changes when replacing the vendor bundle. The application
was also verified in the in-app browser across hidden session resizes.
