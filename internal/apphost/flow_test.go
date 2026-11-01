package apphost

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFlowRejectsMalformedInputBeforeEarlierWrites(t *testing.T) {
	for _, step := range []Request{
		{Action: "type", Text: "before\x00after"},
		{Action: "fill", Target: "id:101", Text: "before\x00after"},
		{Action: "press", Key: "Typo+Delete"},
		{Action: "press", Key: "Ctrl++S"},
		{Action: "click", Coordinates: true, Button: "typo"},
		{Action: "click", Coordinates: true, Clicks: 1000000000},
		{Action: "move", X: math.NaN()},
		{Action: "move", X: math.Inf(1)},
		{Action: "move", X: -1},
		{Action: "scroll", Delta: 1000000000},
		{Action: "scroll", WheelDelta: 32768},
	} {
		req := Request{Steps: []Request{{Action: "fill", Target: "id:101", Text: "must not write"}, step}}
		if err := validateFlow(req); err == nil {
			t.Errorf("invalid trailing input accepted: %+v", step)
		}
	}
}

func TestFlowValidatesAllSteps(t *testing.T) {
	for _, req := range []Request{{Action: "type", Via: "input"}, {Action: "click", Target: "Apply", Via: "guess"}, {Action: "click", Via: "input"}} {
		if validateInputRoute(normalizeRequest(req)) == nil {
			t.Fatalf("invalid input route accepted: %+v", req)
		}
	}
	valid := Request{App: "a1", Steps: []Request{{Action: "fill", Target: "id:101", Text: "hello"}, {Action: "invoke", Target: "Apply"}, {Action: "expect", Target: "id:104", Text: "Applied 1: hello"}}}
	if err := validateFlow(valid); err != nil {
		t.Fatal(err)
	}
	for _, step := range []Request{{Action: "flow"}, {Action: "exec", Text: "command"}, {Action: "fill"}, {Action: "read", Target: "x", App: "a2"}, {Action: "expect", Target: "x", TimeoutMs: 10001}, {Action: "press"}, {Action: "click"}, {Action: "read", Target: "x", Steps: []Request{{Action: "get"}}}} {
		bad := valid
		bad.Steps = append(append([]Request{}, valid.Steps...), step)
		if err := validateFlow(bad); err == nil {
			t.Fatalf("accepted invalid trailing step: %+v", step)
		}
	}
	if err := validateFlow(Request{Steps: make([]Request, 33)}); err == nil {
		t.Fatal("unbounded flow")
	}
}

func TestFlowCLIReportsStoppedAndParsesFile(t *testing.T) {
	var got Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{"status":"stopped","completed":0,"remaining":1,"steps":[{"error":"guard failed"}]}`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test")
	path := filepath.Join(t.TempDir(), "flow.json")
	if err := os.WriteFile(path, []byte(`{"query":"Result","steps":[{"action":"expect","target":"id:104","text":"Ready"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CLI([]string{"--app", "a1", "flow", path}); err == nil {
		t.Fatal("stopped flow must exit nonzero")
	}
	if got.App != "a1" || got.Action != "flow" || got.Query != "Result" || len(got.Steps) != 1 {
		t.Fatalf("invalid packet: %+v", got)
	}
}
