package gui

import "testing"

func TestHeaderSelectionStartsGroupTogglesAndClears(t *testing.T) {
	b := benchmarkBridge(t)
	s := b.session()
	b.apply(inbound{T: "select", ID: 1002, Ctrl: true})
	if s.Focus != 1002 || !s.Pane(1001).Marked || !s.Pane(1002).Marked {
		t.Fatal("Ctrl-click did not include the previously focused terminal")
	}
	b.apply(inbound{T: "select", ID: 1003, Meta: true})
	b.apply(inbound{T: "select", ID: 1002, Ctrl: true})
	if !s.Pane(1001).Marked || s.Pane(1002).Marked || !s.Pane(1003).Marked {
		t.Fatal("additive selection did not preserve or toggle group members")
	}
	b.apply(inbound{T: "select", ID: 1003})
	if s.Focus != 1003 {
		t.Fatal("click did not select the terminal")
	}
	for _, p := range s.Panes {
		if p.Marked {
			t.Fatal("plain click did not clear the multiple selection")
		}
	}
}

func TestHeaderSelectionRejectsStalePaneWithoutChangingMarks(t *testing.T) {
	b := benchmarkBridge(t)
	s := b.session()
	s.Pane(1001).Marked = true
	b.apply(inbound{T: "select", ID: -1})
	if s.Focus != 1001 || !s.Pane(1001).Marked {
		t.Fatal("stale header cleared the current selection")
	}
}
