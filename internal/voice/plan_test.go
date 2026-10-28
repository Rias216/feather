package voice

import (
	"strings"
	"testing"
)

func TestControllerCanAnswerObservationsWithoutWorkspaceActions(t *testing.T) {
	plan, err := Decode([]byte(`{"actions":[],"message":"The focused terminal is running tests."}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(plan, workspace()); err != nil {
		t.Fatal(err)
	}
	for _, message := range []string{"\x1b[2J", strings.Repeat("x", 2001)} {
		if err := Validate(Plan{Message: message}, workspace()); err == nil {
			t.Fatal("accepted an invalid result message")
		}
	}
}

func workspace() Workspace {
	return Workspace{Active: 1, Agents: []string{"codex", "claude", "shell"}, Sessions: []Session{
		{Name: "Work", Focus: 17, Panes: []Pane{{ID: 17, Name: "codex", Running: true}, {ID: 25, Name: "claude", Running: true, Marked: true}}},
		{Name: "Research", Focus: 30, Panes: []Pane{{ID: 30, Name: "codex", Running: true}}},
	}}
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
