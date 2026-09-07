package core

import (
	"strings"
	"testing"

	"github.com/Rias216/feather/internal/tiling"
)

func TestEveryPaneGetsAName(t *testing.T) {
	s := newSession(t, 120, 40)
	for range 3 {
		open(t, s, "echo", echoArgv("hi"))
	}
	seen := map[string]bool{}
	for _, p := range s.Panes {
		name := p.Spec.Name
		if name == "" {
			t.Fatalf("pane %d opened without a name", p.ID)
		}
		if seen[name] {
			t.Errorf("two tiles are both called %q; a name is only useful if it picks one out", name)
		}
		seen[name] = true
		// The name leads, because that is the part that differs; what it is
		// running follows, and whatever the child called itself after that.
		if want := name + " · echo"; !strings.HasPrefix(p.Heading(), want) {
			t.Errorf("heading = %q, want it to start with %q", p.Heading(), want)
		}
	}
}

func TestARestartKeepsThePanesName(t *testing.T) {
	s := newSession(t, 120, 40)
	id := open(t, s, "echo", echoArgv("hi"))
	before := s.Pane(id).Spec.Name
	if err := s.Restart(id); err != nil {
		t.Fatalf("restarting: %v", err)
	}
	if after := s.Pane(id).Spec.Name; after != before {
		t.Errorf("the tile was called %q and came back as %q; a restart is the same tile", before, after)
	}
}

// A closed tile hands its name back, so a long session keeps drawing from the
// whole list rather than working its way down to the end of it.
func TestClosingATileReleasesItsName(t *testing.T) {
	s := newSession(t, 120, 40)
	var ids []tiling.ID
	for range len(paneNames) {
		ids = append(ids, open(t, s, "echo", echoArgv("hi")))
	}
	taken := s.PaneName()
	if taken == "" {
		t.Fatal("no name came back once every one of them was out")
	}
	name := s.Pane(ids[0]).Spec.Name
	s.Close(ids[0])
	if free := s.PaneName(); free != name {
		t.Errorf("the only free name is %q, but %q came back", name, free)
	}
	if !strings.Contains(strings.Join(paneNames, " "), name) {
		t.Errorf("%q is not one of the names", name)
	}
}
