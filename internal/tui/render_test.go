package tui

import (
	"runtime"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

// echoArgv is a command that prints a word and exits, on whichever platform the
// tests happen to be running.
func echoArgv(word string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/c", "echo " + word}
	}
	return []string{"/bin/sh", "-c", "echo " + word}
}

// render draws the session into a plain buffer and returns what it looks like,
// one line per row with trailing blanks trimmed.
func render(s *core.Session, width, height int) string {
	buf := uv.NewScreenBuffer(width, height)
	Draw(buf, s)

	var out strings.Builder
	for y := range height {
		var line strings.Builder
		for x := range width {
			cell := buf.CellAt(x, y)
			if cell == nil || cell.Content == "" {
				line.WriteByte(' ')
				continue
			}
			line.WriteString(cell.Content)
		}
		out.WriteString(strings.TrimRight(line.String(), " "))
		out.WriteByte('\n')
	}
	return out.String()
}

func newSession(t *testing.T, width, height int) *core.Session {
	t.Helper()
	cfg := config.Defaults()
	s := core.NewSession(cfg, core.NewNotifier())
	t.Cleanup(s.Shutdown)
	s.OnResize(tiling.Rect(0, 0, width, height))
	return s
}

func openEcho(t *testing.T, s *core.Session, label, word string) {
	t.Helper()
	spec := core.Spec{Label: label, Icon: "◆", Argv: echoArgv(word)}
	if _, err := s.Open(spec, nil, nil); err != nil {
		t.Fatalf("opening %s: %v", label, err)
	}
}

// waitForText polls until the drawn frame contains want.
func waitForText(t *testing.T, s *core.Session, width, height int, want string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	var frame string
	for time.Now().Before(deadline) {
		frame = render(s, width, height)
		if strings.Contains(frame, want) {
			return frame
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q; frame was:\n%s", want, frame)
	return frame
}

func TestDrawsPaneContentInsideItsFrame(t *testing.T) {
	s := newSession(t, 80, 24)
	openEcho(t, s, "alpha", "HELLO-ALPHA")

	frame := waitForText(t, s, 80, 24, "HELLO-ALPHA")

	// The frame is drawn around it, with the pane's number, its own name and
	// what it is running in the top border rather than costing a row of its own.
	if !strings.Contains(frame, "╭") || !strings.Contains(frame, "╯") {
		t.Errorf("no rounded frame in:\n%s", frame)
	}
	name := s.Panes[0].Spec.Name
	if name == "" {
		t.Fatal("the pane was opened without a name")
	}
	if !strings.Contains(frame, "1 ◆ "+name+" · alpha") {
		t.Errorf("pane title missing from:\n%s", frame)
	}
	// The status bar carries a chip for the pane, under the name it is called by.
	lines := strings.Split(strings.TrimRight(frame, "\n"), "\n")
	if bar := lines[len(lines)-1]; !strings.Contains(bar, name) {
		t.Errorf("status bar = %q, want it to mention the pane", bar)
	}
}

func TestTwoPanesTileSideBySide(t *testing.T) {
	s := newSession(t, 80, 24)
	openEcho(t, s, "alpha", "HELLO-ALPHA")
	openEcho(t, s, "beta", "HELLO-BETA")

	waitForText(t, s, 80, 24, "HELLO-ALPHA")
	frame := waitForText(t, s, 80, 24, "HELLO-BETA")

	if len(s.Geom) != 2 {
		t.Fatalf("want 2 tiles, got %d", len(s.Geom))
	}
	left, right := s.Geom[0].Rect, s.Geom[1].Rect
	if left.Min.X >= right.Min.X {
		t.Errorf("panes are not side by side: %v and %v", left, right)
	}
	if left.Dy() != right.Dy() {
		t.Errorf("columns should be the same height: %v and %v", left, right)
	}
	// Both agents' output is visible at once, which is the entire point.
	if !strings.Contains(frame, "HELLO-ALPHA") || !strings.Contains(frame, "HELLO-BETA") {
		t.Errorf("both panes should be readable at once:\n%s", frame)
	}
}

func TestFocusedPaneIsTheOneThatGetsTheCursor(t *testing.T) {
	s := newSession(t, 80, 24)
	openEcho(t, s, "alpha", "A")
	openEcho(t, s, "beta", "B")

	// The most recently opened pane takes focus.
	if got := s.Focus; got != s.Order()[1] {
		t.Errorf("focus is on pane %d, want the newest", got)
	}
	s.Act(core.Action{Kind: core.ActFocusCycle, N: 1})
	if got := s.Focus; got != s.Order()[0] {
		t.Errorf("cycling did not wrap to the first pane, focus is %d", got)
	}
}

func TestPaletteOverlayListsAgents(t *testing.T) {
	s := newSession(t, 80, 24)
	openEcho(t, s, "alpha", "A")
	s.Act(core.Action{Kind: core.ActPalette})

	frame := render(s, 80, 24)
	if !strings.Contains(frame, "run") {
		t.Errorf("palette panel missing its title:\n%s", frame)
	}
	for _, want := range []string{"claude", "codex", "type to filter"} {
		if !strings.Contains(frame, want) {
			t.Errorf("palette missing %q:\n%s", want, frame)
		}
	}

	// Typing narrows it down, and the best match is what enter would run.
	for _, r := range "codex" {
		s.OnKey(uv.KeyPressEvent{Code: r, Text: string(r)})
	}
	if item, ok := s.Picker.Selected(); !ok || item.Label != "codex" {
		t.Errorf("filtering to codex selected %+v, %v", item, ok)
	}
	if frame := render(s, 80, 24); strings.Contains(frame, "type to filter") {
		t.Error("the placeholder should be gone once something is typed")
	}

	// Backspacing widens it again.
	s.OnKey(uv.KeyPressEvent{Code: uv.KeyBackspace})
	if s.Picker.Query != "code" {
		t.Errorf("query is %q after backspace, want %q", s.Picker.Query, "code")
	}
}

func TestHelpOverlayDescribesTheLeader(t *testing.T) {
	s := newSession(t, 80, 30)
	openEcho(t, s, "alpha", "A")
	s.Act(core.Action{Kind: core.ActHelp})

	frame := render(s, 80, 30)
	if !strings.Contains(frame, "ctrl+b then") {
		t.Errorf("help panel should name the leader:\n%s", frame)
	}
	for _, want := range []string{"command palette", "zoom", "prompt every marked pane"} {
		if !strings.Contains(frame, want) {
			t.Errorf("help missing %q:\n%s", want, frame)
		}
	}
}

func TestLeaderModeShowsItsHints(t *testing.T) {
	s := newSession(t, 90, 24)
	openEcho(t, s, "alpha", "A")

	s.Mode = core.ModeLeader
	frame := render(s, 90, 24)
	lines := strings.Split(strings.TrimRight(frame, "\n"), "\n")
	bar := lines[len(lines)-1]
	for _, want := range []string{"ctrl+b", "split", "zoom", "palette"} {
		if !strings.Contains(bar, want) {
			t.Errorf("leader hints missing %q, bar was %q", want, bar)
		}
	}
}

func TestPromptShowsWhereItIsGoing(t *testing.T) {
	s := newSession(t, 80, 24)
	openEcho(t, s, "alpha", "A")
	openEcho(t, s, "beta", "B")

	// Marking two panes aims the prompt at both of them.
	s.Act(core.Action{Kind: core.ActMarkAll})
	s.Act(core.Action{Kind: core.ActPrompt})
	s.Editor.Text = "refactor this"
	s.Editor.Cursor = len(s.Editor.Text)

	frame := render(s, 80, 24)
	lines := strings.Split(strings.TrimRight(frame, "\n"), "\n")
	bar := lines[len(lines)-1]
	if !strings.Contains(bar, "refactor this") {
		t.Errorf("prompt text missing from %q", bar)
	}
	if !strings.Contains(bar, "alpha") || !strings.Contains(bar, "beta") {
		t.Errorf("prompt should name both targets, bar was %q", bar)
	}
}

func TestZoomGivesOnePaneTheWholeArea(t *testing.T) {
	s := newSession(t, 80, 24)
	openEcho(t, s, "alpha", "A")
	openEcho(t, s, "beta", "B")

	s.Act(core.Action{Kind: core.ActZoom})
	if len(s.Geom) != 1 {
		t.Fatalf("zoomed layout has %d tiles, want 1", len(s.Geom))
	}
	if got, want := s.Geom[0].Rect, s.TilesArea(); got != want {
		t.Errorf("zoomed tile is %v, want the whole area %v", got, want)
	}
	if frame := render(s, 80, 24); !strings.Contains(frame, "zoom") {
		t.Errorf("status bar should say it is zoomed:\n%s", frame)
	}

	s.Act(core.Action{Kind: core.ActZoom})
	if len(s.Geom) != 2 {
		t.Errorf("unzooming left %d tiles, want 2", len(s.Geom))
	}
}

func TestTinyTerminalDoesNotPanic(t *testing.T) {
	s := newSession(t, 80, 24)
	openEcho(t, s, "alpha", "A")
	openEcho(t, s, "beta", "B")

	// Whatever the size, drawing has to survive it: people drag window edges.
	for width := 1; width <= 20; width++ {
		for height := 1; height <= 12; height++ {
			s.OnResize(tiling.Rect(0, 0, width, height))
			render(s, width, height)
		}
	}
}

func TestTruncationCountsDisplayWidth(t *testing.T) {
	buf := uv.NewScreenBuffer(20, 2)
	if got := truncate(buf, "claude", 10); got != "claude" {
		t.Errorf("truncate to 10 gave %q", got)
	}
	if got := truncate(buf, "claude", 4); got != "cla…" {
		t.Errorf("truncate to 4 gave %q", got)
	}
	if got := truncate(buf, "claude", 0); got != "" {
		t.Errorf("truncate to 0 gave %q", got)
	}
	// Wide characters take two columns each, so four columns fits one plus the
	// ellipsis, not two.
	if got := width(buf, truncate(buf, "日本語", 4)); got > 4 {
		t.Errorf("wide truncation used %d columns, want at most 4", got)
	}
}
