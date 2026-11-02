//go:build windows

package apphost

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIntegrationSelectorsHandoffAndWorkerRecovery(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	value := integrationAction(t, m, ctx, Request{Action: "inspect", App: app.ID}).(map[string]any)
	var editorRef, duplicateRef string
	for _, element := range value["elements"].([]UIElement) {
		switch element.ID {
		case "editor":
			editorRef = element.Ref
		case "duplicateOne":
			duplicateRef = element.Ref
		}
	}
	if editorRef == "" || duplicateRef == "" {
		t.Fatal("fixture controls were not discovered")
	}
	for _, req := range []Request{
		{Action: "invoke", Target: "role:Button:Duplicate"},
		{Action: "invoke", Target: "id:duplicateTwo", Via: "input"},
		{Action: "invoke", Target: "id:duplicateTwo"},
		{Action: "fill", Ref: "ref:unknown:1", Text: "must not write"},
	} {
		req.App = app.ID
		if _, err := m.Do(ctx, "audit", req); err == nil {
			t.Fatalf("ambiguous/disabled/stale action accepted: %+v", req)
		}
	}
	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Ref: duplicateRef})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:status", Text: "Duplicate invoked"})

	// Kill only this app's owned automation worker to simulate a provider crash.
	u := hostFor(app.HWND, "controls")
	u.gate <- struct{}{}
	if u.cmd == nil || u.cmd.Process == nil {
		<-u.gate
		t.Fatal("automation worker was not started")
	}
	if err := u.cmd.Process.Kill(); err != nil {
		<-u.gate
		t.Fatal(err)
	}
	<-u.gate
	if _, err := m.Do(ctx, "audit", Request{Action: "get", App: app.ID, Target: "id:editor"}); err == nil {
		t.Fatal("dead worker unexpectedly acknowledged a request")
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: ""})
	if _, err := m.Do(ctx, "audit", Request{Action: "get", App: app.ID, Ref: editorRef}); err == nil {
		t.Fatal("reference from a dead worker remained usable")
	}

	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "id:handoff"})
	integrationAction(t, m, ctx, Request{Action: "wait", App: app.ID, Target: "role:Window:Replacement audit", TimeoutMs: 5000})
	apps := integrationAction(t, m, ctx, Request{Action: "list"}).([]Instance)
	if len(apps) != 1 || apps[0].ID != app.ID || apps[0].HWND == app.HWND {
		t.Fatalf("handoff lost identity or retained the old HWND: %+v", apps)
	}
	if _, err := m.Do(ctx, "audit", Request{Action: "fill", App: app.ID, Window: app.HWND, Target: "id:editor", Text: "stale input"}); err == nil {
		t.Fatal("old-window input reached replacement")
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: ""})
}

func TestIntegrationFileExchangeRejectsEscapeAndOverwrite(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	source := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(source, []byte("retained host data"), 0600); err != nil {
		t.Fatal(err)
	}
	integrationAction(t, m, ctx, Request{Action: "import", App: app.ID, Path: source, Destination: "nested/empty.txt"})
	for _, path := range []string{"..", "../escape.txt", `..\escape.txt`, `C:\host.txt`, `C:relative`, `file:stream`, "CON", "NUL"} {
		for _, req := range []Request{
			{Action: "import", Path: source, Destination: path},
			{Action: "export", Path: path, Destination: filepath.Join(t.TempDir(), "output.txt")},
			{Action: "files", Path: path},
		} {
			req.App = app.ID
			if _, err := m.Do(ctx, "audit", req); err == nil {
				t.Errorf("unsafe %s path accepted: %q", req.Action, path)
			}
		}
	}
	for _, req := range []Request{
		{Action: "import", Path: source, Destination: "nested/empty.txt"},
		{Action: "export", Path: "nested/empty.txt", Destination: source},
		{Action: "import", Path: "relative.txt"},
		{Action: "export", Path: "nested/empty.txt", Destination: "relative.txt"},
		{Action: "import", Path: t.TempDir()},
	} {
		req.App = app.ID
		if _, err := m.Do(ctx, "audit", req); err == nil {
			t.Errorf("invalid transfer accepted: %+v", req)
		}
	}
	if raw, err := os.ReadFile(source); err != nil || string(raw) != "retained host data" {
		t.Fatalf("host destination overwritten: %q %v", raw, err)
	}
	// A linked private directory must not grant a transfer access outside Root.
	t.Run("symlink", func(t *testing.T) {
		host := t.TempDir()
		link := filepath.Join(app.DataDir, "outside-link")
		if err := os.Symlink(host, link); err != nil {
			// Junctions exercise the same Root boundary without requiring the
			// symbolic-link privilege on a normal Windows user account.
			quote := func(path string) string { return "'" + strings.ReplaceAll(path, "'", "''") + "'" }
			cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "New-Item -ItemType Junction -Path "+quote(link)+" -Target "+quote(host)+" -ErrorAction Stop | Out-Null")
			cmd.SysProcAttr = execHideWindow()
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("create boundary test junction: %v: %s", err, output)
			}
		}
		if _, err := m.Do(ctx, "audit", Request{Action: "import", App: app.ID, Path: source, Destination: "outside-link/escape.txt"}); err == nil {
			t.Fatal("import followed a link outside private storage")
		}
		if _, err := os.Stat(filepath.Join(host, "escape.txt")); !os.IsNotExist(err) {
			t.Fatal("escaped file was created:", err)
		}
	})
}

func TestIntegrationOwnerAndEnvironmentIsolation(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	t.Setenv("FEATHER_APP_TOKEN", "test-secret-must-not-inherit")
	t.Setenv("AUDIT_SECRET", "test-secret-must-not-inherit")
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	m.Register("other", "Other owner")
	for _, req := range []Request{{Action: "get", App: app.ID, Target: "id:editor"}, {Action: "force-close", App: app.ID, Confirm: true}, {Action: "select", App: app.ID}} {
		_, err := m.Do(ctx, "other", req)
		// Idempotent force-close of an unknown ID is permitted, but must not
		// affect the other owner's process or reveal its metadata.
		if err == nil && req.Action != "force-close" {
			t.Errorf("other owner reached a private app with %s", req.Action)
		}
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: ""})
	value := integrationAction(t, m, ctx, Request{Action: "exec", App: app.ID, Text: `if ($env:FEATHER_APP_TOKEN -or $env:AUDIT_SECRET) { 'LEAKED' } else { 'CLEAN' }; exit 7`}).(map[string]any)
	if !strings.Contains(str(value["output"]), "CLEAN") || value["error"] == nil || value["exitCode"] != uint32(7) {
		t.Fatalf("credential inheritance or exit status failure: %+v", value)
	}
	deadline, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	result, err := m.Do(deadline, "audit", Request{Action: "exec", App: app.ID, Text: "Start-Sleep -Seconds 20"})
	if err == nil {
		value = result.(map[string]any)
		if !strings.Contains(str(value["error"]), "deadline") {
			t.Fatal("cancelled shell did not report a deadline:", value)
		}
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("unexpected cancellation error:", err)
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: ""})
}
