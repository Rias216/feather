package apphost

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureAppOutput(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = writer
	defer func() { os.Stdout = previous }()
	err = fn()
	writer.Close()
	raw, readErr := io.ReadAll(reader)
	reader.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(raw), err
}

func TestCLITextFlowPreservesProofFailureAndFreshControls(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "stopped"}[stopped], func(t *testing.T) {
			status, outcome := "complete", "returned"
			step := map[string]any{"step": 1, "action": "expect", "elapsedMs": 12.5, "outcome": outcome, "result": map[string]any{"matched": true, "value": "native proof Ω"}}
			if stopped {
				status = "stopped"
				step["outcome"], step["error"] = "unknown; inspect before retrying", "provider failed"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req Request
				json.NewDecoder(r.Body).Decode(&req)
				if req.Action != "flow" || len(req.Steps) != 1 {
					t.Errorf("presentation flag changed packet: %+v", req)
				}
				json.NewEncoder(w).Encode(map[string]any{"app": "a1", "status": status, "completed": 1, "remaining": 0, "elapsedMs": 15, "steps": []any{step}, "observation": map[string]any{"app": "a1", "window": 123, "matched": 1, "scanned": 2, "text": "[2] Button \"Apply\" ref=ref:w:2 disabled\n"}})
			}))
			defer server.Close()
			t.Setenv("FEATHER_APP_URL", server.URL)
			t.Setenv("FEATHER_APP_TOKEN", "test")
			path := filepath.Join(t.TempDir(), "steps.json")
			os.WriteFile(path, []byte(`[{"action":"expect","target":"Apply","property":"enabled","text":"true"}]`), 0600)
			output, err := captureAppOutput(t, func() error { return CLI([]string{"--app", "a1", "flow", "--text", path}) })
			if (err != nil) != stopped {
				t.Fatalf("text changed stopped-flow exit behavior: %v", err)
			}
			for _, proof := range []string{status, `"matched":true`, "native proof Ω", "12.5 ms", "ref=ref:w:2 disabled\n"} {
				if !strings.Contains(output, proof) {
					t.Fatalf("text lost evidence %q: %s", proof, output)
				}
			}
			if stopped && (!strings.Contains(output, "unknown; inspect before retrying") || !strings.Contains(output, "provider failed")) {
				t.Fatalf("failure evidence lost: %s", output)
			}
		})
	}
}

func TestCLITextLaunchPreservesIDReadinessAndObservationErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		json.NewDecoder(r.Body).Decode(&req)
		if req.Action != "launch" || !req.Observe || !req.Overview {
			t.Errorf("text launch did not request discovery: %+v", req)
		}
		w.Write([]byte(`{"instance":{"id":"a7","name":"fixture.exe","mode":"isolated","hwnd":123},"readyError":"control not ready","observationError":"provider busy"}`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test")
	output, err := captureAppOutput(t, func() error { return CLI([]string{"launch", "--text", "fixture.exe"}) })
	if err != nil || !strings.Contains(output, "app a7") || !strings.Contains(output, "readyError: control not ready") || !strings.Contains(output, "observationError: provider busy") {
		t.Fatalf("launch lost retained instance/errors: %s %v", output, err)
	}
}

func TestCLIListOmitsCachedTreesUnlessRequested(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":"a1","name":"fixture.exe","hwnd":123,"marks":1,"elements":[{"id":"cached-control"}]}]`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test")
	for _, full := range []bool{false, true} {
		args := []string{"list"}
		if full {
			args = append(args, "--full")
		}
		output, err := captureAppOutput(t, func() error { return CLI(args) })
		if err != nil || !strings.Contains(output, "a1") || strings.Contains(output, "cached-control") != full {
			t.Fatalf("inventory lost app identity or leaked a control tree: %s %v", output, err)
		}
	}
}
