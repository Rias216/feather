package gui

import "github.com/Rias216/feather/internal/tiling"

// Header selection is atomic on the session thread. The focused terminal is
// the first member when Ctrl-click starts a group; existing marks are reused
// by shared prompts and the independent voice controller.
func (b *bridge) selectPane(msg inbound) {
	s := b.session()
	id := tiling.ID(msg.ID)
	p := s.Pane(id)
	if p == nil {
		return
	}
	if msg.Ctrl || msg.Meta {
		marked := false
		for _, pane := range s.Panes {
			marked = marked || pane.Marked
		}
		if !marked && s.Focus != id {
			if anchor := s.Focused(); anchor != nil {
				anchor.Marked = true
			}
		}
		p.Marked = !p.Marked
	} else {
		for _, pane := range s.Panes {
			pane.Marked = false
		}
	}
	s.SetFocus(id)
	s.Dirty = true
}
