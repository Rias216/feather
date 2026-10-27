package gui

import (
	"path/filepath"
	"testing"

	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

func TestBackgroundOwnershipDoesNotUseSessionNamesOrPositions(t *testing.T) {
	b := benchmarkBridge(t)
	first := b.session()
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	second := b.sessions.New()
	second.Panes = []*core.Pane{{ID: 2001, Generation: 1, Spec: core.Spec{Label: "shell"}}}
	second.Root = tiling.Leaf(2001)
	second.Relayout()
	if first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatal("sessions need distinct background identities")
	}
	firstID, secondID := first.ID, second.ID
	for _, index := range []int{0, 1, 0} {
		b.sessions.Select(index)
		b.sessions.Active().Name = "renamed"
		out := b.state()
		if out.SessionID != b.sessions.Active().ID {
			t.Fatal("background target did not follow the active session")
		}
		if first.ID != firstID || second.ID != secondID {
			t.Fatal("renaming or switching replaced a background identity")
		}
		for _, terminal := range out.Terminals {
			want := firstID
			if terminal.ID == 2001 {
				want = secondID
			}
			if terminal.SessionID != want {
				t.Fatalf("terminal %d belongs to %q, want %q", terminal.ID, terminal.SessionID, want)
			}
		}
		if out.Overview[0].ID != firstID || out.Overview[1].ID != secondID {
			t.Fatal("overview lost session background ownership")
		}
	}
}
