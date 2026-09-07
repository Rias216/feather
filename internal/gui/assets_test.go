package gui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, name string) string {
	t.Helper()
	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	return string(data)
}

func TestFrontendIsFullyEmbedded(t *testing.T) {
	// A missing asset only shows up as a blank window at run time, which is a
	// slow way to find out.
	for _, name := range []string{
		"index.html", "app.js", "git.js", "voice.js", "voice.css", "style.css", "workspace.css",
		"vendor/xterm.js", "vendor/xterm.css", "vendor/xterm-addon-canvas.js",
	} {
		if read(t, name) == "" {
			t.Errorf("%s is embedded but empty", name)
		}
	}
}

func TestEveryTerminalUsesCanvasRendering(t *testing.T) {
	addon := read(t, "vendor/xterm-addon-canvas.js")
	if !strings.Contains(addon, "tryDrawCustomChar") || !strings.Contains(addon, "customGlyphs") {
		t.Error("canvas renderer does not include custom terminal glyph drawing")
	}
	js := read(t, "app.js")
	if strings.Count(js, "installTerminalRenderer(term);") != 2 {
		t.Error("the metrics probe and pane terminals do not share the canvas renderer")
	}
	if strings.Count(js, "customGlyphs: true") != 2 {
		t.Error("custom glyph rendering is not enabled for every terminal")
	}
}

func TestHiddenElementsAreActuallyHidden(t *testing.T) {
	css := read(t, "style.css")

	// The `hidden` attribute only carries user-agent specificity, so any id rule
	// setting a display outranks it and the element stays on screen. That is how
	// the overlay's scrim — a 42% black wash and a 2px blur — ended up painted
	// across the whole app, which looks exactly like a broken renderer.
	rule, ok := ruleFor(css, "[hidden]")
	if !ok || !strings.Contains(rule, "display: none !important") {
		t.Error("nothing in the stylesheet makes [hidden] outrank an id rule's display")
	}
}

// ruleFor returns the body of the first `selector { ... }` block, which is
// enough to see whether it sets a property.
func ruleFor(css, selector string) (string, bool) {
	at := strings.Index(css, selector+" {")
	if at < 0 {
		return "", false
	}
	rest := css[at:]
	end := strings.Index(rest, "}")
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

func TestFrontendLoadsItsScriptsInTheRightOrder(t *testing.T) {
	html := read(t, "index.html")

	// app.js is a module and so is deferred; the terminal library is a classic
	// script and must already be on the page by the time the module runs.
	xterm := strings.Index(html, "/vendor/xterm.js")
	canvas := strings.Index(html, "/vendor/xterm-addon-canvas.js")
	app := strings.Index(html, "/app.js")
	if xterm < 0 || canvas < 0 || app < 0 {
		t.Fatal("the page does not load every terminal script")
	}
	if xterm > canvas || canvas > app {
		t.Error("the terminal renderer is loaded in the wrong order")
	}

	// The error reporter has to be installed before the module, because a
	// module that fails to resolve its imports never runs its own handlers.
	if reporter := strings.Index(html, "__featherLog"); reporter < 0 || reporter > app {
		t.Error("the page's error reporter is installed too late to catch a failed module load")
	}
}

func TestStylesheetCoversEveryStatusLevel(t *testing.T) {
	css := read(t, "style.css")
	// levelName produces these, and an unstyled one is invisible text.
	for _, level := range []string{"toast-info", "toast-warn", "toast-error"} {
		if !strings.Contains(css, "."+level) {
			t.Errorf("no style for .%s", level)
		}
	}
}

func TestBrowserIsPersistentAndIsolated(t *testing.T) {
	js := read(t, "app.js")
	// Web content never enters the app's own origin, and a token never reaches
	// the page.
	for _, bad := range []string{`createElement("iframe")`, `FEATHER_BROWSER_TOKEN`} {
		if strings.Contains(js, bad) {
			t.Errorf("unsafe browser frontend: %s", bad)
		}
	}
	for _, want := range []string{"browser-host", "browserAction", "browser-image", "directory-dialog"} {
		if !strings.Contains(js, want) {
			t.Errorf("missing %s", want)
		}
	}
	// The panel is painted a region at a time and the browser is a region of
	// its own, so a redraw of the tile list cannot take the live viewport with
	// it. Rewriting the whole panel would, which is why nothing may.
	for _, want := range []string{`paint(sideView`, `id="side-view"`, `id="browser-host"`} {
		if !strings.Contains(js, want) {
			t.Errorf("the panel is not painted a region at a time: missing %s", want)
		}
	}
	if strings.Count(js, "sidebar.innerHTML") != 1 {
		t.Error("the panel shell should be built once and then only painted into")
	}
}

func TestTheSidebarAndTilesAreLaidOutFromGosCells(t *testing.T) {
	js := read(t, "app.js")
	// Every part of the window is positioned from the same numbers Go used to
	// lay the tiles out; a panel measured in pixels here would overlap the
	// tiles by however much the two disagreed.
	for _, want := range []string{"side.x * cell.w", "side.w * cell.w", "strip.x * cell.w", "strip.w * cell.w"} {
		if !strings.Contains(js, want) {
			t.Errorf("a panel is not placed from %q", want)
		}
	}
}

func TestSessionsSurviveBeingSwitchedAwayFrom(t *testing.T) {
	js := read(t, "app.js")
	// A pane missing from the session on screen may still be running in
	// another one. Disposing it would throw away the only copy of its
	// scrollback, which switching sessions is not a reason to do.
	for _, want := range []string{"s.alive", "card.hidden = true"} {
		if !strings.Contains(js, want) {
			t.Errorf("the page cannot tell a closed pane from a hidden one: missing %s", want)
		}
	}
}

func TestThePanelLeadsWithWhateverWantsAPerson(t *testing.T) {
	js := read(t, "app.js")
	// The panel is worth its width only if it answers the question the tiles
	// cannot: which of them has stopped and is waiting on you. Everything it
	// used to open with — a tile count, an uptime, a wall of launchers — was
	// either visible by looking at the window or one keypress away.
	for _, want := range []string{"headlineHTML(side)", "side.attention", "gitPanel.update(tileView.changes, side)"} {
		if !strings.Contains(js, want) {
			t.Errorf("the tiles view no longer starts from %q", want)
		}
	}
	for _, gone := range []string{"function sparkline(", "space-stats", `stat(space.tiles`} {
		if strings.Contains(js, gone) {
			t.Errorf("%s is back in the panel; it says nothing a person can act on", gone)
		}
	}

	css := read(t, "style.css")
	// Each condition needs a colour of its own, or "waiting" reads the same as
	// "idle" and the whole distinction was for nothing.
	for _, want := range []string{".row-work.waiting", ".row-work.working", ".row-work.exited", ".headline.wants"} {
		if !strings.Contains(css, want) {
			t.Errorf("%s has no style, so it cannot be told apart at a glance", want)
		}
	}
}

func TestTheFrontendParses(t *testing.T) {
	// A syntax error in app.js does not fail the build, does not fail any of
	// the tests above, and shows up as a blank window with nothing in the log.
	// Node is not a dependency — it is just the parser most likely to be
	// lying around — so this skips rather than fails where there is none.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node to parse with")
	}
	dir := t.TempDir()
	// The .mjs extension is what tells node this is a module; as .js it would
	// be parsed as CommonJS and reject the imports.
	path := filepath.Join(dir, "app.mjs")
	if err := os.WriteFile(path, []byte(read(t, "app.js")), 0o600); err != nil {
		t.Fatalf("writing a copy to parse: %v", err)
	}
	if out, err := exec.Command(node, "--check", path).CombinedOutput(); err != nil {
		t.Errorf("app.js does not parse:\n%s", out)
	}
}
