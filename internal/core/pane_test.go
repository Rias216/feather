package core

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// echoArgv is a command that prints a word and exits, on whichever platform
// the tests happen to be running.
func echoArgv(word string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/c", "echo " + word}
	}
	return []string{"/bin/sh", "-c", "echo " + word}
}

// shellArgv is a command that reads from its input and stays running.
func shellArgv() []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe"}
	}
	return []string{"/bin/sh"}
}

func screen(p *Pane) string {
	cols, rows := p.Size()
	return p.Text(0, 0, rows-1, cols-1)
}

// eventually polls until the condition holds, and fails with the pane's screen
// so a broken expectation is debuggable.
func eventually(t *testing.T, p *Pane, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; screen was:\n%s", what, screen(p))
}

func spawnTest(t *testing.T, argv []string, cols, rows int) (*Pane, *Notifier) {
	t.Helper()
	n := NewNotifier()
	p, err := Spawn(SpawnOptions{
		ID: 1, Spec: Spec{Label: "test", Argv: argv},
		Cols: cols, Rows: rows, Scrollback: 200, Notifier: n,
	})
	if err != nil {
		t.Fatalf("spawn %v: %v", argv, err)
	}
	t.Cleanup(p.Close)
	return p, n
}

func TestPaneShowsWhatTheChildPrinted(t *testing.T) {
	p, n := spawnTest(t, echoArgv("feather-lives"), 40, 10)

	eventually(t, p, "the child's output", func() bool {
		return strings.Contains(screen(p), "feather-lives")
	})

	select {
	case info := <-n.Exits:
		if info.Pane != p.ID {
			t.Errorf("exit reported for pane %d, want %d", info.Pane, p.ID)
		}
		if info.Code != 0 {
			t.Errorf("exit code %d (%s), want 0", info.Code, info.Err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the child never reported its exit")
	}

	if p.Running() {
		t.Error("pane still reports itself as running")
	}
}

func TestPaneReportsAFailingExitCode(t *testing.T) {
	argv := []string{"/bin/sh", "-c", "exit 3"}
	if runtime.GOOS == "windows" {
		argv = []string{"cmd.exe", "/c", "exit 3"}
	}
	_, n := spawnTest(t, argv, 20, 5)

	select {
	case info := <-n.Exits:
		if info.Code != 3 {
			t.Errorf("exit code %d, want 3", info.Code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the child never reported its exit")
	}
}

func TestTypingReachesTheChild(t *testing.T) {
	p, _ := spawnTest(t, shellArgv(), 60, 12)

	// Wait for the shell to be listening before typing at it.
	eventually(t, p, "a shell prompt", func() bool {
		return strings.TrimSpace(screen(p)) != ""
	})

	p.Submit("echo feather-ok")
	eventually(t, p, "the command's output", func() bool {
		// The command itself is echoed too, so this only proves delivery once
		// the word appears somewhere other than the line just typed.
		return strings.Count(screen(p), "feather-ok") >= 2
	})
}

func TestResizeReachesBothEnds(t *testing.T) {
	p, _ := spawnTest(t, shellArgv(), 40, 10)

	p.Resize(100, 30)
	if cols, rows := p.Size(); cols != 100 || rows != 30 {
		t.Errorf("pane reports %dx%d, want 100x30", cols, rows)
	}
	// The emulator must agree, or drawing will read cells that do not exist.
	var w, h int
	p.Read(func(s *Screen) { w, h = s.Cols(), s.Rows() })
	if w != 100 || h != 30 {
		t.Errorf("emulator is %dx%d, want 100x30", w, h)
	}

	// A zero size is nonsense no child can cope with, so it is clamped.
	p.Resize(0, 0)
	if cols, rows := p.Size(); cols < 1 || rows < 1 {
		t.Errorf("degenerate resize gave %dx%d", cols, rows)
	}
}

func TestClosedPaneIgnoresInput(t *testing.T) {
	p, n := spawnTest(t, echoArgv("bye"), 20, 5)
	select {
	case <-n.Exits:
	case <-time.After(15 * time.Second):
		t.Fatal("the child never exited")
	}

	// Writing to a finished pane must be a no-op rather than a panic or a
	// blocked goroutine, since panes are kept on screen after they exit.
	done := make(chan struct{})
	go func() {
		p.Submit("this should go nowhere")
		p.SendText("nor this")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("writing to a finished pane blocked")
	}
}

func TestTextTrimsTrailingPadding(t *testing.T) {
	p, _ := spawnTest(t, echoArgv("padded"), 40, 6)
	eventually(t, p, "output", func() bool {
		return strings.Contains(screen(p), "padded")
	})

	for _, line := range strings.Split(screen(p), "\n") {
		if strings.HasSuffix(line, " ") {
			t.Errorf("line %q keeps its blank padding", line)
		}
	}
}
