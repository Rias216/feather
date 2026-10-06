package apphost

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotFilterKeepsTargetsAndEscapesText(t *testing.T) {
	elements := []UIElement{
		{Mark: 2, Ref: "ref:w:2", Name: "Apply\nforged", Type: "Button", Enabled: true, Patterns: []string{"Invoke"}},
		{Mark: 7, Ref: "ref:w:7", Name: "Apply disabled", Type: "Button", Patterns: []string{"Invoke"}},
		{Mark: 9, Name: "Apply hidden", Enabled: true, Offscreen: true, Patterns: []string{"Invoke"}},
	}
	filtered := filterSnapshot(elements, Request{Query: "APPLY", Interactive: true})
	if len(filtered) != 1 || filtered[0].Mark != 2 || filtered[0].Ref != "ref:w:2" {
		t.Fatalf("targets changed: %+v", filtered)
	}
	text := snapshotText(filtered)
	if strings.Count(text, "\n") != 1 || !strings.Contains(text, `Apply\nforged`) {
		t.Fatalf("unescaped control text: %q", text)
	}
}

func TestJSONTargetAliases(t *testing.T) {
	for _, target := range []string{"id:101", "id:ref:literal"} {
		req := normalizeRequest(Request{Action: "fill", Target: target})
		if req.ElementID != strings.TrimPrefix(target, "id:") || req.Mark != 0 || req.Ref != "" {
			t.Fatalf("literal id misparsed: %+v", req)
		}
	}
	for alias, action := range map[string]string{"fill": "type", "set": "type", "read": "get", "invoke": "click", "press": "key"} {
		req := normalizeRequest(Request{Action: alias, Target: "ref:w:7"})
		if req.Action != action || req.Ref != "ref:w:7" {
			t.Fatalf("%s: %+v", alias, req)
		}
	}
	if req := normalizeRequest(Request{Action: "attach", Target: "123"}); req.Mark != 0 {
		t.Fatal("attach target was reinterpreted")
	}
	if req := normalizeRequest(Request{Action: "get", Target: "7", Ref: "ref:w:1"}); req.Mark != 0 {
		t.Fatal("explicit ref overwritten")
	}
}

func TestSnapshotCLIAndRequestAppSelection(t *testing.T) {
	var got Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{"app":"a1","text":"","matched":0,"scanned":0}`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test")
	if err := CLI([]string{"--app", "a1", "snapshot", "--find", "save", "--interactive", "--max", "500", "--screenshot", "app.png", "--json"}); err != nil {
		t.Fatal(err)
	}
	if got.App != "a1" || got.Action != "snapshot" || got.Query != "save" || !got.Interactive || got.MaxElements != 500 || !filepath.IsAbs(got.Path) || filepath.Base(got.Path) != "app.png" {
		t.Fatalf("bad snapshot request: %+v", got)
	}
	if err := CLI([]string{"--app", "a1", "request", `{"action":"get","app":"","target":"Apply"}`}); err != nil {
		t.Fatal(err)
	}
	if got.App != "a1" {
		t.Fatalf("CLI app lost: %+v", got)
	}
	if err := CLI([]string{"--app", "a1", "request", `{"action":"get","app":"a2"}`}); err != nil {
		t.Fatal(err)
	}
	if got.App != "a2" {
		t.Fatal("explicit JSON app overwritten")
	}
	for _, args := range [][]string{{"snapshot", "--max", "0"}, {"snapshot", "--find"}, {"snapshot", "--bogus"}} {
		if err := CLI(args); err == nil {
			t.Fatalf("accepted invalid arguments %v", args)
		}
	}
}
