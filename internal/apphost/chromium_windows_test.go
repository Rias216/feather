//go:build windows

package apphost

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrivateChromiumRenderer(t *testing.T) {
	browser := os.Getenv("FEATHER_CHROMIUM_FIXTURE")
	if browser == "" {
		t.Skip("set FEATHER_CHROMIUM_FIXTURE to an installed Chromium browser")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><title>Feather renderer ready</title><style>body{background:#cfe8ff;font:24px sans-serif}</style><h1>Feather renderer ready</h1><button onclick="this.textContent='Renderer clicked'">Renderer working</button>`)
	}))
	defer server.Close()
	m := NewManager()
	defer m.Close()
	m.Register("chromium-test", "Chromium regression")
	value, err := m.Do(t.Context(), "chromium-test", Request{Action: "launch", Path: browser, Args: []string{"--no-first-run", "--no-default-browser-check", "--disable-component-update", "--disable-background-networking", "--enable-logging=stderr", server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	app := value.(Instance)
	if app.Isolation == nil || !app.Isolation.Clipboard {
		t.Fatal("Chromium clipboard compatibility is not disclosed")
	}
	deadline := time.Now().Add(10 * time.Second)
	var snapshot any
	for time.Now().Before(deadline) {
		snapshot, err = m.Do(t.Context(), "chromium-test", Request{Action: "snapshot", App: app.ID, Overview: true})
		if err == nil && strings.Contains(fmt.Sprint(snapshot), "Renderer working") {
			proof, err := m.Do(t.Context(), "chromium-test", Request{Action: "flow", App: app.ID, Steps: []Request{
				{Action: "invoke", Target: "role:Button:Renderer working", Via: "input"},
				{Action: "expect", Target: "role:Button:Renderer clicked", Property: "name", Text: "Renderer clicked", TimeoutMs: 5000},
			}})
			if err != nil || proof.(map[string]any)["status"] != "complete" || proof.(map[string]any)["completed"] != 2 {
				t.Fatal("renderer input failed", proof, err)
			}
			if artifacts := os.Getenv("FEATHER_LAB_ARTIFACTS"); artifacts != "" {
				if err := os.MkdirAll(artifacts, 0700); err != nil {
					t.Fatal(err)
				}
				if _, err := m.Do(t.Context(), "chromium-test", Request{Action: "screenshot", App: app.ID, Path: filepath.Join(artifacts, "chromium-renderer.png")}); err != nil {
					t.Fatal(err)
				}
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	diagnostic, diagnosticErr := m.Do(t.Context(), "chromium-test", Request{Action: "diagnostics", App: app.ID})
	if artifacts := os.Getenv("FEATHER_LAB_ARTIFACTS"); artifacts != "" {
		os.MkdirAll(artifacts, 0700)
		os.WriteFile(filepath.Join(artifacts, "chromium-renderer.log"), []byte(fmt.Sprintf("snapshot: %v\ndiagnostics: %v\nerror: %v", snapshot, diagnostic, diagnosticErr)), 0600)
		m.Do(t.Context(), "chromium-test", Request{Action: "screenshot", App: app.ID, Path: filepath.Join(artifacts, "chromium-failure.png")})
	}
	t.Fatalf("Chromium renderer did not reach its local document: %v; diagnostics: %v (%v)", snapshot, diagnostic, diagnosticErr)
}
