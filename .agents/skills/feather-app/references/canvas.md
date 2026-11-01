# Canvas and viewport gestures

These operations work with the current app and its current native coordinate
space. They contain no application names, saved layouts, artwork or pixel maps.

1. Launch with `capture:true,landmarks:true` (or select the intended app). The
   launch response then includes controls, pixels and native region hints in
   one tool turn. Use exposed controls for settings and
   commands. For a custom surface, request a screenshot and, if useful, a filtered
   `snapshot` with `geometry:true,overview:false`. Request `screenshot` with
   `landmarks:true` for large flat-color rectangle candidates from the actual
   pixels, useful for paper, drawing surfaces, editors and other plain regions.
   These are coordinate hints, not semantic controls: cross-check them with the
   image, status text and control bounds. Bounds are native client
   `x,y,width,height`. Use status text for the document size, scale or zoom when
   available. A viewport's bounds are not necessarily its document's bounds.
   When a screenshot's region hints already establish the required surface,
   avoid dumping the full control tree. Use a narrow snapshot query only for
   missing settings or geometry.
2. Derive points from those current observations. Coordinates use the screenshot's
   **nativeWidth/nativeHeight**, even when its image is smaller. For example,
   a native coordinate is the image coordinate times nativeWidth/imageWidth.
   Re-observe after resizing, changing zoom, scrolling or replacing the surface.
   Never assume a fixed window size or document origin. Keep drawing points at
   least 5% inside the observed document region to avoid clipping at its edges.
3. Use `stroke` with `points:[[x,y],...]` for a complete drag. Two points make a
   straight drag; more points preserve a path's corners. The current app tool
   determines the effect: drawing, selection, panning or another drag operation.
   No tool draws an imported/generated bitmap or moves the system cursor.
4. If a drawing brush polls hardware button state and ignores held window
   messages, use `stamp:true` to place native brush clicks along the path. Set a
   brush width in the app that overlaps the `spacing` (default 2 native pixels).
   For speed, an 8-pixel brush with spacing 4 usually gives continuous lines.
   Set such a numeric field with `fill` plus `commit:"Enter"`: text read-back
   alone may not apply the setting. Commit focuses and sends the key to that
   same field, avoiding an unfocused Enter that changes a different control.
   This mode is for brushes: it is not a substitute for dragging selections or
   resizing shapes, and each click may create an undo entry in the application.
   For ordinary brush-based outline drawing, choose stamp mode directly; reserve
   held drag mode for selections, shapes and other interactions that need it.
5. Batch settings and all planned strokes into one `flow` with
   `observe:false,capture:true`. This returns result pixels directly; do not add
   a separate screenshot of the same state or repaint without evidence of a
   problem. Never increase stamp spacing to the brush width: that creates gaps;
   keep spacing at most half the committed width. Use readiness `expect` for known transitions rather than
   another model turn. A failing flow stops without replay; inspect its completed
   steps and current pixels, then resume only unfinished work. Native paths are
   bounded, validate all coordinates before pressing, and release on errors.
6. Inspect one completed screenshot and verify the actual output. Use each app's
   observed save/export controls. Input clicks resolve an app's owned popup menus
   as well as child controls. UIA `via:native` remains available, but some modal
   commands block their provider until the dialog closes. Export a known private
   file directly; the receipt verifies its bytes without a redundant file list.
   In a file-path edit use `fill` with `appFile:"your-file.png"` instead of text:
   Feather resolves that relative private app file to its absolute UI path and
   verifies the field. The matching export source is just `your-file.png`.
   This also works for imported-file fields in any application. Don't type a bare
   relative filename into a dialog that may select a different folder.

Screenshot metadata reports the last app-local cursor; it never represents the
user's hardware pointer. A tool return establishes delivery, not that an
arbitrary application accepted a gesture. Verify the application result.
