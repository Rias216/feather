package voice

import (
	"fmt"
	"strconv"
	"strings"
)

// Builtin intentionally has an explicit prompt boundary. Words such as "close"
// inside a prompt are text, and unrecognized speech never reaches a terminal.
func Builtin(text string, w Workspace) (Plan, error) {
	text = strings.TrimSpace(text)
	lower := strings.ToLower(strings.TrimRight(text, ".!?"))
	makePlan := func(a Action) (Plan, error) { return Plan{Actions: []Action{a}}, nil }
	for _, prefix := range []struct{ prefix, kind, value string }{
		{"prompt marked:", "prompt", "marked"}, {"prompt marked ", "prompt", "marked"},
		{"dictate marked:", "dictate", "marked"}, {"dictate marked ", "dictate", "marked"},
		{"prompt:", "prompt", ""}, {"prompt ", "prompt", ""}, {"dictate:", "dictate", ""}, {"dictate ", "dictate", ""},
	} {
		if strings.HasPrefix(strings.ToLower(text), prefix.prefix) {
			return makePlan(Action{Kind: prefix.kind, Value: prefix.value, Text: strings.TrimSpace(text[len(prefix.prefix):])})
		}
	}
	for _, prefix := range []string{"select session ", "switch to session ", "session "} {
		if strings.HasPrefix(lower, prefix) {
			name := strings.TrimSpace(lower[len(prefix):])
			match := 0
			if n := number(name); n > 0 && n <= len(w.Sessions) {
				match = n
			} else {
				for i, s := range w.Sessions {
					if strings.EqualFold(s.Name, name) {
						if match != 0 {
							return Plan{}, fmt.Errorf("several sessions have that name; use a number")
						}
						match = i + 1
					}
				}
			}
			if match == 0 {
				return Plan{}, fmt.Errorf("session %q was not found", name)
			}
			return makePlan(Action{Kind: "session_select", Session: match})
		}
	}
	for _, prefix := range []string{"select window ", "select pane ", "select agent ", "focus ", "window ", "pane "} {
		if strings.HasPrefix(lower, prefix) && w.Active > 0 && w.Active <= len(w.Sessions) {
			name := strings.TrimSpace(lower[len(prefix):])
			panes := w.Sessions[w.Active-1].Panes
			id := 0
			if n := number(name); n > 0 && n <= len(panes) {
				id = panes[n-1].ID
			} else {
				for _, p := range panes {
					if strings.EqualFold(p.Name, name) {
						if id != 0 {
							return Plan{}, fmt.Errorf("several panes match; select a window number")
						}
						id = p.ID
					}
				}
			}
			if id == 0 {
				return Plan{}, fmt.Errorf("window %q was not found", name)
			}
			return makePlan(Action{Kind: "focus", Pane: id})
		}
	}
	for _, p := range []struct{ prefix, kind string }{
		{"new session called ", "session_new"}, {"new session ", "session_new"}, {"rename session ", "session_rename"},
		{"change directory to ", "directory"}, {"open browser ", "browser"},
	} {
		if strings.HasPrefix(lower, p.prefix) {
			return makePlan(Action{Kind: p.kind, Text: strings.TrimSpace(text[len(p.prefix):])})
		}
	}
	for _, prefix := range []string{"new agent ", "launch ", "start agent "} {
		if strings.HasPrefix(lower, prefix) {
			return makePlan(Action{Kind: "launch", Value: strings.TrimSpace(lower[len(prefix):])})
		}
	}
	direct := map[string]Action{
		"new session": {Kind: "session_new"}, "close session": {Kind: "session_close"},
		"close window": {Kind: "close"}, "close pane": {Kind: "close"}, "restart agent": {Kind: "restart"},
		"mark window": {Kind: "mark"}, "mark pane": {Kind: "mark"}, "mark all": {Kind: "mark_all"},
		"zoom": {Kind: "zoom"}, "rotate": {Kind: "rotate"}, "balance": {Kind: "balance"},
		"split beside": {Kind: "split", Value: "beside"}, "split below": {Kind: "split", Value: "below"},
		"show sidebar": {Kind: "sidebar", Value: "show"}, "hide sidebar": {Kind: "sidebar", Value: "hide"},
		"help": {Kind: "help"}, "open palette": {Kind: "palette"}, "quit feather": {Kind: "quit"},
		"send": {Kind: "key", Value: "enter"}, "press enter": {Kind: "key", Value: "enter"},
		"cancel": {Kind: "key", Value: "escape"}, "interrupt agent": {Kind: "key", Value: "ctrl+c"},
	}
	if a, ok := direct[lower]; ok {
		return makePlan(a)
	}
	for _, p := range []struct{ prefix, kind string }{{"layout ", "layout"}, {"show ", "sidebar"}, {"press ", "key"}, {"scroll ", "scroll"}} {
		if strings.HasPrefix(lower, p.prefix) {
			return makePlan(Action{Kind: p.kind, Value: strings.TrimSpace(lower[len(p.prefix):])})
		}
	}
	return Plan{}, fmt.Errorf("command not understood; configure a voice controller for natural language, or try 'select window two'")
}
func number(s string) int {
	// Dictation engines often spell spoken numbers as homophones.
	switch s {
	case "to", "too":
		return 2
	case "for", "fore":
		return 4
	}
	for i, word := range []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"} {
		if s == word {
			return i
		}
	}
	n, _ := strconv.Atoi(s)
	return n
}
