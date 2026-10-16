package core

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

	uv "github.com/charmbracelet/ultraviolet"
)

// Confirmation is a pending workspace replacement. Frontends display this
// state and call ConfirmPending; ordinary terminal input cannot accept it.
type Confirmation struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Text         string `json:"text"`
	ConfirmLabel string `json:"confirmLabel"`
	preset       string
	panes        []*Pane
}

var nextConfirmation atomic.Uint64

// RequestPreset is the interactive entry point. Startup can use OpenPreset on
// an empty session without asking for confirmation.
func (s *Session) RequestPreset(name string) error {
	preset, ok := s.Cfg.Preset(name)
	if !ok || len(preset.Panes) == 0 {
		return fmt.Errorf("preset %q is missing or has no panes", name)
	}
	if len(s.Panes) == 0 {
		return s.OpenPreset(name)
	}
	s.Confirmation = &Confirmation{
		ID:   "confirmation-" + strconv.FormatUint(nextConfirmation.Add(1), 10),
		Kind: "preset", Title: "Replace this session with " + name + "?",
		Text:         fmt.Sprintf("Closes all %d current panes and starts %s. Unsaved work in those programs may be lost.", len(s.Panes), strings.Join(preset.Panes, ", ")),
		ConfirmLabel: "Replace panes", preset: name, panes: append([]*Pane(nil), s.Panes...),
	}
	s.DirectoryMode, s.DirectoryConfirm, s.Editor = "", false, nil
	s.Mode, s.Picker = ModeConfirm, nil
	s.Dirty = true
	return nil
}

func (s *Session) ConfirmPending(accept bool) error {
	pending := s.Confirmation
	active := s.Mode == ModeConfirm
	s.Confirmation = nil
	if s.Mode == ModeConfirm {
		s.Mode = ModeNormal
	}
	s.Dirty = true
	if pending == nil || !accept {
		return nil
	}
	if !active {
		return fmt.Errorf("confirmation is no longer active; select the preset again")
	}
	if len(pending.panes) != len(s.Panes) {
		return fmt.Errorf("workspace changed while confirmation was open; select the preset again")
	}
	for index, pane := range pending.panes {
		if pane != s.Panes[index] {
			return fmt.Errorf("workspace changed while confirmation was open; select the preset again")
		}
	}
	return s.OpenPreset(pending.preset)
}

func (s *Session) keyConfirmation(ev uv.KeyPressEvent) {
	switch uv.Key(ev).String() {
	case "y", "Y":
		if err := s.ConfirmPending(true); err != nil {
			s.Say(Error, "%v", err)
		}
	case "n", "N", "esc", "ctrl+c":
		_ = s.ConfirmPending(false)
	}
}

func (s *Session) BeginRename() {
	s.DirectoryMode, s.DirectoryConfirm, s.Confirmation = "", false, nil
	s.Editor = NewEditor()
	s.Editor.set(s.Name)
	s.Mode = ModeRename
	s.Dirty = true
}

func (s *Session) keyRename(ev uv.KeyPressEvent) {
	switch uv.Key(ev).String() {
	case "enter":
		if s.Editor != nil {
			name := strings.TrimSpace(s.Editor.Text)
			if name != "" {
				s.Name = name
			}
		}
		s.Mode, s.Editor = ModeNormal, nil
	case "esc", "ctrl+c":
		s.Mode, s.Editor = ModeNormal, nil
	default:
		// Reuse line editing, preserving rename mode after ordinary keys.
		if uv.Key(ev).String() != "alt+enter" {
			s.keyPrompt(ev)
		}
	}
}
