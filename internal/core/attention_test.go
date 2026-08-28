package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/tiling"
)

func TestLauncherAvailabilityRefreshesWithoutBlocking(t *testing.T) {
	s := newSession(t, 120, 40)
	name := "feather-test-launcher"
	if runtime.GOOS == "windows" {
		name += ".cmd"
	}
	bin := filepath.Join(t.TempDir(), name)
	if s.executableReady(bin) {
		t.Fatal("missing executable was ready")
	}
	if err := os.WriteFile(bin, []byte("exit\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if s.executableReady(bin) {
		t.Fatal("cached availability changed before refresh")
	}
	availability := s.executables[bin]
	availability.result.Store(&executableResult{at: time.Now().Add(-time.Minute)})
	if s.executableReady(bin) {
		t.Fatal("refresh did not return the cached result")
	}
	waitFor(t, "launcher refresh", func() bool { return availability.result.Load().found && !availability.checking.Load() })
	if !s.executableReady(bin) {
		t.Fatal("refreshed executable was not ready")
	}
	if err := os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	if !s.executableReady(bin) {
		t.Fatal("cached executable was rechecked synchronously")
	}
	if _, err := s.validateSpec(Spec{Argv: []string{bin}}); err == nil {
		t.Fatal("launch validation trusted cached availability")
	}
	t.Setenv("PATH", t.TempDir())
	if s.executableReady(bin) {
		t.Fatal("PATH change reused old availability")
	}
}

func TestAskingRecognisesAQuestionAndNothingElse(t *testing.T) {
	asks := []string{
		"Do you want me to update the tests too?",
		"│ Apply this patch? (y/n)                            │",
		"Continue? [y/N]",
		"  Press enter to continue",
		"Are you sure you want to overwrite main.go",
		"Would you like me to run the suite",
	}
	for _, line := range asks {
		if !asking(line) {
			t.Errorf("did not read %q as a question", line)
		}
	}

	// The cost of a false positive is somebody walking over to a pane that did
	// not want them, and doing that twice teaches them to ignore the panel.
	quiet := []string{
		"",
		"  ✓ 12 tests passed in 0.4s",
		"$ ",
		"rias@desktop MINGW64 ~/Desktop/feather (master)",
		"wrote internal/tiling/tree.go",
		"go: downloading github.com/charmbracelet/x/vt v0.1.0",
		"?? .qa/agent.py",
	}
	for _, line := range quiet {
		if asking(line) {
			t.Errorf("read %q as a question", line)
		}
	}
}

func TestWorkSeparatesWaitingFromMerelyQuiet(t *testing.T) {
	s := newSession(t, 120, 40)
	id := open(t, s, "shell", shellArgv())

	// Nothing has been sampled yet, so the classification runs live off a pane
	// that is running and has printed nothing anyone asked about.
	if got := s.Work(id); got != "idle" && got != "working" && got != "running" {
		t.Fatalf("a fresh pane reads as %q", got)
	}

	s.lines[id] = "Do you want me to write the tests as well?"
	s.states[id] = &workState{state: s.classify(id), since: time.Now().Add(-4 * time.Minute)}
	if got := s.Work(id); got != "waiting" {
		t.Errorf("a pane sitting on a question reads as %q, want waiting", got)
	}
	if got := s.WorkSince(id); got < 3*time.Minute {
		t.Errorf("it has been waiting %s, want about four minutes", got)
	}

	s.lines[id] = "  ✓ 12 tests passed"
	s.states[id] = &workState{state: s.classify(id), since: time.Now()}
	if got := s.Work(id); got == "waiting" {
		t.Error("a pane that printed a result is waiting for nobody")
	}
}

func TestAttentionPrefersTheDeadOverTheMerelyStuck(t *testing.T) {
	s := newSession(t, 160, 40)
	first := open(t, s, "shell", shellArgv())
	second := open(t, s, "shell", shellArgv())

	if _, ok := s.Attention(); ok {
		t.Error("two running panes claimed to want something")
	}

	s.lines[first] = "Shall I continue?"
	s.states[first] = &workState{state: "waiting", since: time.Now().Add(-time.Minute)}
	got, ok := s.Attention()
	if !ok || got != first {
		t.Fatalf("attention is %v (%v), want the pane that asked", got, ok)
	}
	if n := s.Waiting(); n != 1 {
		t.Errorf("%d panes are waiting, want 1", n)
	}

	// A pane that died outranks one that is only stuck: the question can wait,
	// and the corpse cannot answer at all.
	s.Pane(second).setState(func() { s.Pane(second).status = Exited })
	s.states[second] = &workState{state: "exited", since: time.Now()}
	if got, _ := s.Attention(); got != second {
		t.Errorf("attention stayed on %v, want the pane that exited", got)
	}
	if n := s.Waiting(); n != 2 {
		t.Errorf("%d panes want a person, want 2", n)
	}
}

func TestAttentionPicksWhicheverHasWaitedLongest(t *testing.T) {
	s := newSession(t, 160, 40)
	recent := open(t, s, "shell", shellArgv())
	patient := open(t, s, "shell", shellArgv())

	s.lines[recent] = "Continue? (y/n)"
	s.states[recent] = &workState{state: "waiting", since: time.Now().Add(-10 * time.Second)}
	s.lines[patient] = "Continue? (y/n)"
	s.states[patient] = &workState{state: "waiting", since: time.Now().Add(-9 * time.Minute)}

	if got, _ := s.Attention(); got != patient {
		t.Errorf("attention is on %v, want the one that has been waiting nine minutes", got)
	}
}

func TestASessionWithNoPanesWantsNothing(t *testing.T) {
	s := newSession(t, 80, 24)
	if _, ok := s.Attention(); ok {
		t.Error("an empty session asked for a person")
	}
	if got := s.Work(tiling.ID(42)); got != "" {
		t.Errorf("a pane that does not exist is %q", got)
	}
	if got := s.WorkSince(tiling.ID(42)); got != 0 {
		t.Errorf("a pane that does not exist has been that way for %s", got)
	}
}
