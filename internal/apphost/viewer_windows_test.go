//go:build windows

package apphost

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIntegrationViewerInChromium(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	var browser string
	for _, path := range []string{filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"), filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe")} {
		if _, err := os.Stat(path); err == nil {
			browser = path
			break
		}
	}
	if browser == "" {
		t.Skip("no installed Chromium browser")
	}
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop", Width: 1000, Height: 700}).(Instance)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Desktop: desktop.ID, Path: fixture}).(Instance)
	integrationAction(t, m, ctx, Request{Action: "focus", App: app.ID, Target: "id:editor"})
	source, err := os.ReadFile("../gui/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(source), "// App Lab —")
	if start < 0 {
		t.Fatal("could not find production App Lab source")
	}
	end := strings.Index(string(source)[start:], `cards.addEventListener("click"`)
	if end < 0 {
		t.Fatal("could not find production App Lab source")
	}
	bootstrap, err := os.ReadFile("testdata/viewer_browser.js")
	if err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(map[string]any{"sidebar": map[string]any{"open": true, "tab": "app", "appSession": "browser-audit", "appInstances": m.Instances()}})
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(string(bootstrap), "CONFIG", string(config), 1)
	script = strings.Replace(script, "// APP_LAB_SOURCE", string(source)[start:start+end], 1)
	results := make(chan []string, 1)
	var resultOnce sync.Once
	assets := http.FileServer(http.Dir("../gui/assets"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><title>App Lab browser audit</title><link rel="stylesheet" href="/style.css"><link rel="stylesheet" href="/workspace.css"><style>body{overflow:auto}#app-host{position:relative;width:720px;height:800px;margin:16px}</style></head><body><section id="app-host"></section><script src="/viewer.js"></script></body></html>`)
		case "/viewer.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			io.WriteString(w, script)
		case "/action":
			var message struct {
				Session, RequestID string
				AppRequest         Request
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&message); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			req := message.AppRequest
			// This test bridge only controls the two explicitly owned fixtures.
			if req.Path != "" || req.App != desktop.ID && req.App != app.ID || (req.Action != "frame" && req.Action != "screenshot" && req.Action != "resize" && req.Action != "type" && req.Action != "desktop-theme" && req.Action != "pointer") {
				http.Error(w, "unsupported viewer test action", 400)
				return
			}
			req.UserInput = true
			value, err := m.Do(r.Context(), "audit", req)
			if req.Action == "resize" || req.Action == "type" {
				t.Logf("viewer %s: %+v, error %v", req.Action, value, err)
			}
			failure := ""
			if err != nil {
				failure = err.Error()
			}
			apps := []Instance{}
			for _, instance := range m.Instances() {
				if instance.ID == desktop.ID || instance.ID == app.ID {
					apps = append(apps, instance)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"session": message.Session, "requestId": message.RequestID, "app": req.App, "action": req.Action, "value": value, "error": failure, "apps": apps})
		case "/result":
			var failures []string
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&failures); err != nil {
				failures = []string{err.Error()}
			}
			resultOnce.Do(func() { results <- failures })
		default:
			assets.ServeHTTP(w, r)
		}
	}))
	defer server.Close()
	viewer := integrationAction(t, m, ctx, Request{Action: "launch", Path: browser, Args: []string{"--no-first-run", "--no-default-browser-check", "--window-size=1000,950", "--app=" + server.URL}, TimeoutMs: 30000}).(Instance)
	defer integrationAction(t, m, ctx, Request{Action: "force-close", App: viewer.ID, Confirm: true})
	select {
	case failures := <-results:
		if len(failures) > 0 {
			frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: viewer.ID, Quality: 100}).(*FrameResult)
			saveIntegrationFrame(t, frame, "viewer-failure")
			t.Fatal(strings.Join(failures, "\n"))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("browser did not return its viewer test results")
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: "Browser viewer text"})
	apps := integrationAction(t, m, ctx, Request{Action: "list"}).([]Instance)
	for _, instance := range apps {
		if instance.Active && instance.ID != viewer.ID {
			t.Fatal("local viewer controls changed the agent's active target")
		}
	}
	frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: viewer.ID, Quality: 100}).(*FrameResult)
	saveIntegrationFrame(t, frame, "viewer")
}
