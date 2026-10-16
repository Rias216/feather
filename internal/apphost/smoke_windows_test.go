//go:build windows

package apphost

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestSmokeNotepadPipeline is a live integration test: set FEATHER_SMOKE=1 to
// run it. It launches Notepad offscreen, drives it through the full pipeline —
// launch, persistent-UIA inspect, type, get, key, close — and verifies the
// round trip. It exists so the "MCP for any app" claim is proven, not assumed.
func TestSmokeNotepadPipeline(t *testing.T) {
	if os.Getenv("FEATHER_SMOKE") != "1" {
		t.Skip("set FEATHER_SMOKE=1 to run the live notepad pipeline")
	}

	m := NewManager()
	defer m.Close()
	m.Register("smoke", "tester")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	res, err := m.Do(ctx, "smoke", Request{Action: "launch", Path: "notepad.exe"})
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	inst, ok := res.(Instance)
	if !ok || inst.PID == 0 {
		t.Fatalf("launch returned no instance: %+v", res)
	}
	t.Logf("launched notepad pid=%d hwnd=%d title=%q", inst.PID, inst.HWND, inst.Title)

	if _, err := m.Do(ctx, "smoke", Request{Action: "wait"}); err != nil {
		t.Fatalf("wait for window: %v", err)
	}

	res, err = m.Do(ctx, "smoke", Request{Action: "inspect"})
	if err != nil {
		t.Fatalf("inspect via persistent UIA host: %v", err)
	}
	elements, ok := res.(map[string]any)["elements"].([]UIElement)
	if !ok {
		t.Fatalf("inspect returned no elements: %+v", res)
	}
	t.Logf("inspect found %d controls", len(elements))

	var edit UIElement
	found := false
	for _, e := range elements {
		isEdit := strings.EqualFold(e.Type, "Edit") || strings.EqualFold(e.Type, "Document") ||
			(strings.EqualFold(e.Type, "Pane") && strings.Contains(strings.ToLower(e.Class), "edit"))
		if isEdit {
			edit, found = e, true
			break
		}
	}
	if !found {
		for _, e := range elements {
			t.Logf("  mark=%d type=%s name=%q id=%q handle=%d", e.Mark, e.Type, e.Name, e.ID, e.Handle)
		}
		t.Fatal("no edit control found in notepad")
	}

	const text = "hello feather smoke"
	if _, err := m.Do(ctx, "smoke", Request{Action: "type", Handle: edit.Handle, Text: text}); err != nil {
		if _, err2 := m.Do(ctx, "smoke", Request{Action: "type", Mark: edit.Mark, Text: text}); err2 != nil {
			t.Fatalf("type: %v then %v", err, err2)
		}
	}

	res, err = m.Do(ctx, "smoke", Request{Action: "get", Handle: edit.Handle})
	if err != nil {
		res, err = m.Do(ctx, "smoke", Request{Action: "get", Mark: edit.Mark})
		if err != nil {
			t.Fatalf("get: %v", err)
		}
	}
	value, _ := res.(map[string]any)["value"].(string)
	if !strings.Contains(value, text) {
		t.Fatalf("get read back %q, want it to contain %q", value, text)
	}
	t.Logf("read back %q", value)

	if _, err := m.Do(ctx, "smoke", Request{Action: "key", Key: "ctrl+s"}); err != nil {
		t.Fatalf("key: %v", err)
	}
	// A shortcut must trigger the native command, not just report that fake
	// modifier messages were queued. Save As is a modal surface of the same app.
	if _, err := m.Do(ctx, "smoke", Request{Action: "wait", ElementID: "Save", TimeoutMs: 3000}); err != nil {
		t.Fatalf("native save shortcut did not expose Save As controls: %v", err)
	}

	res, err = m.Do(ctx, "smoke", Request{Action: "close", App: inst.ID})
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if !isWindowAlive(nativeHandle(inst.HWND), inst.PID) {
		t.Fatal("graceful close killed an app with a pending save dialog")
	}
	if closing, ok := res.(map[string]any); !ok || closing["closing"] != inst.ID {
		t.Fatalf("pending close = %+v", res)
	}
	if _, err := m.Do(ctx, "smoke", Request{Action: "force-close", App: inst.ID, Confirm: true}); err != nil {
		t.Fatalf("acknowledged force-close: %v", err)
	}

	list, _ := m.Do(ctx, "smoke", Request{Action: "list"})
	instances, _ := list.([]Instance)
	if len(instances) != 0 {
		t.Fatalf("expected 0 instances after close, got %d", len(instances))
	}
	t.Log("full pipeline round trip OK")
}
