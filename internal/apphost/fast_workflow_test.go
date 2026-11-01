package apphost

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSnapshotDistinguishesEmptyUnknownAndReadOnlyValues(t *testing.T) {
	controls := []UIElement{
		{ID: "empty", Type: "Edit", Name: "Input", ValueKnown: true, Enabled: true},
		{ID: "unknown", Type: "Document", Name: "Document", Enabled: true},
		{ID: "output", Type: "Edit", Name: "Output", ValueKnown: true, ReadOnly: true, Enabled: true},
	}
	for _, text := range []string{snapshotText(controls), compactSnapshotText(controls, controls)} {
		lines := strings.Split(strings.TrimSpace(text), "\n")
		if len(lines) != 3 || !strings.Contains(lines[0], `value=""`) || strings.Contains(lines[1], "value=") || !strings.Contains(lines[2], "read-only") || !strings.Contains(lines[2], `value=""`) {
			t.Fatal("observation hides empty/unknown/read-only distinction:", text)
		}
	}
}

func TestSnapshotOverviewKeepsDisabledActionsWithoutDocumentRows(t *testing.T) {
	elements := []UIElement{
		{Mark: 1, Ref: "ref:w:1", Type: "Window", Name: "GitHub Desktop", Enabled: true},
		{Mark: 2, Ref: "ref:w:2", Type: "ComboBox", Name: "Commit summary", Enabled: true},
		{Mark: 3, Ref: "ref:w:3", Type: "Button", Name: "Commit 18 files to master", Enabled: false},
		{Mark: 4, Type: "DataItem", Name: "Line 1 added"},
		{Mark: 5, Type: "CheckBox", Name: "Line 1 added", Enabled: true, Patterns: []string{"Toggle"}},
		{Mark: 6, Type: "Text", Name: "Long document contents"},
	}
	got := filterSnapshot(elements, Request{Overview: true})
	if len(got) != 3 || got[2].Ref != "ref:w:3" || got[2].Enabled {
		t.Fatalf("overview lost disabled action or included document rows: %+v", got)
	}
	if got := filterSnapshot(elements, Request{Overview: true, Query: "commit"}); len(got) != 2 {
		t.Fatalf("overview search failed: %+v", got)
	}
	if got := filterSnapshot(elements, Request{}); len(got) != len(elements) {
		t.Fatal("full snapshots changed")
	}
}

func TestCLIOverviewAndLocalHelp(t *testing.T) {
	calls := 0
	var got Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{"app":"a1","text":"","matched":0,"scanned":0}`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test")
	for _, args := range [][]string{{"launch", "--help"}, {"--app", "a1", "snapshot", "-h"}, {"--connection", "missing.json", "flow", "--help"}} {
		if err := CLI(args); err != nil {
			t.Fatalf("local help %v: %v", args, err)
		}
	}
	if calls != 0 {
		t.Fatalf("help sent %d app requests", calls)
	}
	if err := CLI([]string{"--app", "a1", "snapshot", "--overview", "--json"}); err != nil {
		t.Fatal(err)
	}
	if got.App != "a1" || !got.Overview || got.Action != "snapshot" {
		t.Fatalf("overview not forwarded: %+v", got)
	}
	if err := CLI([]string{"--app", "a1", "snapshot", "--text"}); err != nil {
		t.Fatal(err)
	}
	if err := CLI([]string{"launch", "--overview", "--ready", "role:Button:Apply", "--mode", "isolated", "custom-app.exe", "--custom-option"}); err != nil {
		t.Fatal(err)
	}
	if !got.Observe || !got.Overview || got.Ready != "role:Button:Apply" || got.Path != "custom-app.exe" || got.Mode != "isolated" || len(got.Args) != 1 || got.Args[0] != "--custom-option" {
		t.Fatalf("launch discovery lost options or app arguments: %+v", got)
	}
	before := calls
	if err := CLI([]string{"launch", "--invalid", "custom-app.exe"}); err == nil || calls != before {
		t.Fatal("invalid launch flag reached the app server")
	}
}

func TestCLIProviderErrorDoesNotSuggestConnectionRecovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "control is disabled", http.StatusBadRequest)
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test")
	err := CLI([]string{"--app", "a1", "invoke", "Apply"})
	if err == nil || !strings.Contains(err.Error(), "control is disabled") || strings.Contains(err.Error(), "restarted") {
		t.Fatalf("misleading provider error: %v", err)
	}
}

func TestEnabledGuardPreflight(t *testing.T) {
	for _, text := range []string{"true", "false", "yes"} {
		err := validateFlow(Request{Steps: []Request{{Action: "expect", Target: "Apply", Property: "enabled", Text: text}}})
		if (err == nil) != (text != "yes") {
			t.Fatalf("invalid readiness validation for %q: %v", text, err)
		}
	}
}
