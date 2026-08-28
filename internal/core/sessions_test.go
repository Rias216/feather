package core

import (
	"testing"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/tiling"
)

func newSessions(t *testing.T, cols, rows int) *Sessions {
	t.Helper()
	w := NewSessions(config.Defaults(), NewNotifier())
	t.Cleanup(w.Shutdown)
	w.Resize(tiling.Rect(0, 0, cols, rows))
	return w
}

func TestASecondSessionInheritsTheChromeAndTheDirectory(t *testing.T) {
	w := newSessions(t, 200, 50)
	first := w.Active()
	first.Rail, first.Sidebar = true, true
	if err := first.SetDirectory("."); err != nil {
		t.Fatalf("setting the directory: %v", err)
	}

	second := w.New()
	if w.Active() != second {
		t.Error("a new session did not come to the front")
	}
	if !second.Rail || !second.Sidebar {
		t.Error("a new session opened with the panels shut")
	}
	if got, want := second.Workspace().Path, first.Workspace().Path; got != want {
		t.Errorf("started in %q, want the directory it was opened from, %q", got, want)
	}
	if second.Name == first.Name {
		t.Errorf("both sessions are called %q", second.Name)
	}
	if len(second.Panes) == 0 {
		t.Error("a new session opened with nothing in it")
	}
}

func TestPaneIdentifiersAreUniqueAcrossSessions(t *testing.T) {
	// Exits arrive on one notifier shared by every session. Two sessions each
	// numbering their panes from one would make an exit ambiguous, and the
	// wrong pane would be marked dead.
	w := newSessions(t, 200, 50)
	open(t, w.Active(), "shell", shellArgv())
	second := w.New()
	open(t, second, "shell", shellArgv())

	seen := map[tiling.ID]bool{}
	for _, s := range w.All() {
		for _, p := range s.Panes {
			if seen[p.ID] {
				t.Fatalf("pane %d appears in two sessions", p.ID)
			}
			seen[p.ID] = true
		}
	}
	if len(seen) < 2 {
		t.Fatalf("expected panes in both sessions, found %d", len(seen))
	}
}

func TestAnExitReachesTheSessionThatStartedIt(t *testing.T) {
	w := newSessions(t, 200, 50)
	first := w.Active()
	id := open(t, first, "shell", shellArgv())
	w.New()

	if owner := w.Owner(id); owner != first {
		t.Fatal("the pane's owner is not the session it was opened in")
	}
	// An exit for a pane nobody owns is not an error; its session has gone.
	w.Exit(ExitInfo{Pane: tiling.ID(999999)})
}

func TestSteppingWrapsAndSelectingIgnoresNonsense(t *testing.T) {
	w := newSessions(t, 200, 50)
	w.New()
	w.New()
	if got := w.Index(); got != 2 {
		t.Fatalf("active is %d, want the session just opened", got)
	}

	w.Step(1)
	if got := w.Index(); got != 0 {
		t.Errorf("stepping past the end left %d, want it to wrap to 0", got)
	}
	w.Step(-1)
	if got := w.Index(); got != 2 {
		t.Errorf("stepping back past the start left %d, want it to wrap to 2", got)
	}

	w.Select(-1)
	w.Select(99)
	if got := w.Index(); got != 2 {
		t.Errorf("an out-of-range selection moved to %d", got)
	}
}

func TestClosingTheLastSessionQuitsInsteadOfLeavingNothing(t *testing.T) {
	w := newSessions(t, 200, 50)
	w.New()
	w.Close(1)
	if len(w.All()) != 1 {
		t.Fatalf("closing left %d sessions, want 1", len(w.All()))
	}
	if w.Quitting() {
		t.Error("closing one of two sessions asked feather to quit")
	}

	w.Close(0)
	if len(w.All()) != 1 {
		t.Errorf("closing the last session left %d, want it kept", len(w.All()))
	}
	if !w.Quitting() {
		t.Error("closing the last session did not quit")
	}
}

func TestTheRailAppearsOnlyWhenThereIsSomethingToList(t *testing.T) {
	w := newSessions(t, 200, 50)
	s := w.Active()
	s.Rail = true
	if got := s.RailWidth(); got != 0 {
		t.Errorf("a lone session reserved %d columns for a list of one", got)
	}

	w.New()
	if got := w.Active().RailWidth(); got == 0 {
		t.Error("a second session did not bring the rail out")
	}
	// The tiles keep their room: a rail that squeezed them out would be a rail
	// nobody wanted.
	narrow := newSessions(t, minTiles+4, 50)
	narrow.Active().Rail = true
	narrow.New()
	if got := narrow.Active().RailWidth(); got != 0 {
		t.Errorf("the rail took %d columns out of a window with no room", got)
	}
}

func TestPeersDescribesWhereASessionSits(t *testing.T) {
	lone := newSession(t, 80, 24)
	if index, total := lone.Peers(); index != 0 || total != 1 {
		t.Errorf("a session on its own says %d of %d, want 0 of 1", index, total)
	}

	w := newSessions(t, 200, 50)
	w.New()
	if index, total := w.Active().Peers(); index != 1 || total != 2 {
		t.Errorf("the second of two says %d of %d, want 1 of 2", index, total)
	}
}
