package voice

import (
	"strings"
	"testing"
)

func workspace() Workspace {
	return Workspace{Active: 1, Agents: []string{"codex", "claude", "shell"}, Sessions: []Session{
		{Name: "Work", Focus: 17, Panes: []Pane{{ID: 17, Name: "codex", Running: true}, {ID: 25, Name: "claude", Running: true, Marked: true}}},
		{Name: "Research", Focus: 30, Panes: []Pane{{ID: 30, Name: "codex", Running: true}}},
	}}
}

func TestBuiltinTargetsAndLiteralPrompt(t *testing.T) {
	cases := []struct {
		text string
		want Action
	}{
		{"Select window two.", Action{Kind: "focus", Pane: 25}},
		{"Select window to", Action{Kind: "focus", Pane: 25}},
		{"select agent claude", Action{Kind: "focus", Pane: 25}},
		{"select session research", Action{Kind: "session_select", Session: 2}},
		{"new session called API", Action{Kind: "session_new", Text: "API"}},
		{"new agent codex", Action{Kind: "launch", Value: "codex"}},
		{"Prompt: close window then quit feather!", Action{Kind: "prompt", Text: "close window then quit feather!"}},
		{"prompt marked: Explain HTTP.", Action{Kind: "prompt", Value: "marked", Text: "Explain HTTP."}},
		{"Dictate: Fix this!", Action{Kind: "dictate", Text: "Fix this!"}},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			p, err := Builtin(c.text, workspace())
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Actions) != 1 || p.Actions[0] != c.want {
				t.Fatalf("got %+v", p)
			}
			if err := Validate(p, workspace()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestBuiltinRejectsAmbiguousOrUnrecognizedSpeech(t *testing.T) {
	w := workspace()
	w.Sessions[0].Panes[1].Name = "codex"
	for _, text := range []string{"select agent codex", "select window 99", "this is some background conversation"} {
		if _, err := Builtin(text, w); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}
func TestValidateComposedLaunchPrompt(t *testing.T) {
	w := workspace()
	p := Plan{Actions: []Action{{Kind: "session_new", Text: "API"}, {Kind: "launch", Value: "codex"}, {Kind: "prompt", Text: "Build the endpoint"}}}
	if err := Validate(p, w); err != nil {
		t.Fatal(err)
	}
	if len(w.Sessions) != 2 || len(w.Sessions[0].Panes) != 2 {
		t.Fatal("validation mutated input")
	}
}
func TestValidateRejectsEntireBadPlan(t *testing.T) {
	for _, a := range []Action{
		{Kind: "eval", Text: "quit()"}, {Kind: "focus", Pane: 999}, {Kind: "focus", Pane: 30}, {Kind: "launch", Value: "arbitrary.exe"},
		{Kind: "session_select", Session: 99}, {Kind: "key", Value: "ctrl+alt+delete"}, {Kind: "prompt", Text: "\x1b[2J"},
		{Kind: "prompt", Text: strings.Repeat("a", 32001)}, {Kind: "prompt", Text: "hello", Pane: 17, Value: "marked"},
		{Kind: "sidebar", Value: "anything"}, {Kind: "layout", Value: "unknown"}, {Kind: "prompt", Text: "hello", Session: 2},
	} {
		t.Run(a.Kind+a.Value, func(t *testing.T) {
			if err := Validate(Plan{Actions: []Action{{Kind: "session_new"}, a}}, workspace()); err == nil {
				t.Fatalf("accepted %+v", a)
			}
		})
	}
	if err := Validate(Plan{Actions: []Action{{Kind: "close"}, {Kind: "prompt", Text: "oops"}}}, workspace()); err == nil {
		t.Fatal("allowed actions after close")
	}
}
func TestDecodeRejectsUnknownFieldsAndTrailingData(t *testing.T) {
	for _, s := range []string{"not JSON", `{"actions":[{"kind":"quit","shell":"evil"}]}`, `{"actions":[]} {"actions":[]}`, "```json\n{}\n```"} {
		if _, err := Decode([]byte(s)); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
