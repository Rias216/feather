package core

import (
	"reflect"
	"testing"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/tiling"
	uv "github.com/charmbracelet/ultraviolet"
)

func TestClosingSolePanePreservesOtherSessions(t *testing.T) {
	w := newSessions(t, 160, 40)
	first := w.Active()
	firstID := open(t, first, "shell", shellArgv())
	second := w.New()
	secondID := second.Focus
	second.Close(secondID)
	if w.Quitting() || len(w.All()) != 1 || w.Active() != first || !first.Pane(firstID).Running() || w.Owner(secondID) != nil {
		t.Fatal("closing the second session's last pane affected its running peer")
	}
	first.Close(firstID)
	if !w.Quitting() {
		t.Fatal("closing the final session's final pane did not quit")
	}
}

func TestClosingBackgroundSolePanePreservesActiveSession(t *testing.T) {
	w := newSessions(t, 160, 40)
	first := w.Active()
	id := open(t, first, "shell", shellArgv())
	second := w.New()
	first.Close(id)
	if w.Quitting() || len(w.All()) != 1 || w.Active() != second || !second.Focused().Running() {
		t.Fatal("closing a background session displaced or stopped the active session")
	}
}

func TestSplitFocusedClonesBareCommandAndRestartDirectory(t *testing.T) {
	s := newSession(t, 160, 40)
	defer s.Shutdown()
	spec, err := s.SpecForArgv(shellArgv())
	if err != nil {
		t.Fatal(err)
	}
	spec.Label = "bare command absent from agent config"
	spec.Env = map[string]string{"FEATHER_SPLIT_TEST": "original"}
	id, err := s.Open(spec, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := s.RestartHere(id, dir, true); err != nil {
		t.Fatal(err)
	}
	original := s.Focused()
	secondID, err := s.SplitFocused(Below)
	if err != nil {
		t.Fatal(err)
	}
	second := s.Pane(secondID)
	if !reflect.DeepEqual(second.Spec.Argv, original.Spec.Argv) || second.WorkDir() != dir || second.Spec.Label != original.Spec.Label {
		t.Fatalf("split changed runnable command/directory: %+v vs %+v", second.Spec, original.Spec)
	}
	if second.Spec.Name == original.Spec.Name || second.Generation == original.Generation || second.ID == original.ID {
		t.Fatal("split reused the original pane's identity")
	}
	second.Spec.Env["FEATHER_SPLIT_TEST"] = "new"
	if original.Spec.Env["FEATHER_SPLIT_TEST"] != "original" {
		t.Fatal("split shares a mutable environment map with its source")
	}
}

func TestPresetConfirmationPreservesPanesUntilAccepted(t *testing.T) {
	s := newSession(t, 160, 40)
	id := open(t, s, "original", shellArgv())
	original := s.Pane(id)
	s.Cfg.Presets = []config.Preset{{Name: "replacement", Layout: tiling.Columns, Panes: []string{"shell"}}}
	s.Act(Action{Kind: ActPreset, Preset: "replacement"})
	if s.Mode != ModeConfirm || s.Confirmation == nil || !original.Running() || s.Focus != id {
		t.Fatal("selecting a preset replaced panes before confirmation")
	}
	s.OnPaste("y")
	s.OnKey(uv.KeyPressEvent{Code: uv.KeyEnter})
	if s.Mode != ModeConfirm || !original.Running() {
		t.Fatal("terminal paste or an accidental Enter accepted destructive replacement")
	}
	if err := s.ConfirmPending(false); err != nil || s.Pane(id) != original || !original.Running() {
		t.Fatal("cancelling preset replacement changed the original pane", err)
	}
	if err := s.RequestPreset("replacement"); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmPending(true); err != nil {
		t.Fatal(err)
	}
	if s.Pane(id) != nil || len(s.Panes) != 1 || s.Mode != ModeNormal || s.Confirmation != nil {
		t.Fatal("accepted replacement did not complete")
	}
}

func TestSessionRenameUsesEditorWithoutPromptingPane(t *testing.T) {
	s := newSession(t, 100, 30)
	s.Name = "original"
	s.Act(Action{Kind: ActSessionRename})
	s.OnKey(uv.KeyPressEvent{Code: 'u', Mod: uv.ModCtrl})
	s.OnPaste("  API\nwork  ")
	s.OnKey(uv.KeyPressEvent{Code: uv.KeyEnter})
	if s.Name != "APIwork" || s.Mode != ModeNormal || len(s.History) != 0 {
		t.Fatalf("rename state: name=%q mode=%v history=%v", s.Name, s.Mode, s.History)
	}
	s.BeginRename()
	s.OnPaste("cancelled")
	s.OnKey(uv.KeyPressEvent{Code: uv.KeyEscape})
	if s.Name != "APIwork" || s.Editor != nil {
		t.Fatal("cancelled rename changed the name")
	}
}

func TestPresetConfirmationCannotReplaceChangedWorkspace(t *testing.T) {
	s := newSession(t, 160, 40)
	id := open(t, s, "original", shellArgv())
	s.Cfg.Presets = []config.Preset{{Name: "replacement", Layout: tiling.Columns, Panes: []string{"shell"}}}
	if err := s.RequestPreset("replacement"); err != nil {
		t.Fatal(err)
	}
	if err := s.Restart(id); err != nil {
		t.Fatal(err)
	}
	replacement := s.Pane(id)
	if err := s.ConfirmPending(true); err == nil {
		t.Fatal("stale confirmation was accepted after the pane restarted")
	}
	if s.Pane(id) != replacement || !replacement.Running() {
		t.Fatal("stale confirmation stopped the new process")
	}
}

func TestConfirmationIdentifiersAreUniqueAcrossRequestsAndSessions(t *testing.T) {
	w := newSessions(t, 160, 40)
	first := w.Active()
	open(t, first, "shell", shellArgv())
	second := w.New()
	w.Active().Cfg.Presets = []config.Preset{{Name: "replacement", Layout: tiling.Columns, Panes: []string{"shell"}}}
	seen := map[string]bool{}
	for _, session := range []*Session{first, second, first} {
		if err := session.RequestPreset("replacement"); err != nil {
			t.Fatal(err)
		}
		id := session.Confirmation.ID
		if id == "" || seen[id] {
			t.Fatalf("confirmation reused an identity: %q", id)
		}
		seen[id] = true
		if err := session.ConfirmPending(false); err != nil {
			t.Fatal(err)
		}
	}
}
