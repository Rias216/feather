package apphost

import (
	"context"
	"testing"
	"time"
)

func TestInstancesStayResponsiveDuringRegistryWork(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("owner1", "agent")
	o := m.owners["owner1"]
	o.mu.Lock()
	o.instances["a1"] = &instanceInternal{Instance: Instance{ID: "a1", Owner: "owner1", Title: "Editor", Elements: []UIElement{{Name: "large control tree"}}}}
	o.order, o.active = []string{"a1"}, "a1"
	o.publishSnapshot()
	// Hold the same lock used while launch waits for the native window.
	defer o.mu.Unlock()
	done := make(chan []Instance, 1)
	go func() { done <- m.Instances() }()
	select {
	case list := <-done:
		if len(list) != 1 || list[0].ID != "a1" || !list[0].Active || len(list[0].Elements) != 0 {
			t.Fatalf("snapshot = %+v", list)
		}
	case <-time.After(time.Second):
		t.Fatal("metadata blocked behind native registry work")
	}
}

func TestRegistryCallbackCanReadInstances(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("owner1", "agent")
	called := make(chan struct{}, 1)
	m.OnChange = func(ownerID, action string) {
		m.Instances()
		called <- struct{}{}
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.Do(context.Background(), "owner1", Request{Action: "close", App: "gone"})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("close callback deadlocked while reading instances")
	}
	select {
	case <-called:
	default:
		t.Fatal("close callback was not delivered")
	}
}

func TestAppManagerRegisterAndRevoke(t *testing.T) {
	m := NewManager()
	defer m.Close()

	env := m.Register("owner1", "test-agent")
	if env["FEATHER_APP_URL"] == "" || env["FEATHER_APP_TOKEN"] == "" {
		t.Fatal("expected FEATHER_APP_URL and FEATHER_APP_TOKEN in registered env")
	}

	res, err := m.Do(context.Background(), "owner1", Request{Action: "list"})
	if err != nil {
		t.Fatalf("expected list to succeed: %v", err)
	}
	list, ok := res.([]Instance)
	if !ok || len(list) != 0 {
		t.Fatalf("expected empty instance list, got %v", res)
	}

	m.Revoke("owner1")
	_, err = m.Do(context.Background(), "owner1", Request{Action: "list"})
	if err == nil {
		t.Fatal("expected error after revoke")
	}
}

func TestConnectionPersistenceAndRecovery(t *testing.T) {
	t.Setenv("AppData", t.TempDir()) // os.UserConfigDir on Windows

	m := NewManager()
	defer m.Close()

	env := m.Register("42:1", "test-agent")
	url, token := env["FEATHER_APP_URL"], env["FEATHER_APP_TOKEN"]

	conns := LoadConnections()
	if len(conns) != 1 {
		t.Fatalf("expected 1 persisted connection, got %d", len(conns))
	}
	if conns[0].URL != url || conns[0].Token != token {
		t.Fatalf("persisted connection mismatch: %+v", conns[0])
	}

	// A client with stale env credentials recovers onto the persisted one.
	if _, _, err := postAction("http://127.0.0.1:1", "deadbeef", []byte(`{"action":"list"}`)); err == nil {
		t.Fatal("stale credentials should fail")
	}
	rec, err := recoverConnection([]byte(`{"action":"list"}`))
	if err != nil {
		t.Fatalf("recovery failed: %v", err)
	}
	if rec.URL != url {
		t.Fatalf("recovered %q, want %q", rec.URL, url)
	}

	// Revoke removes the file, so nothing stale is left behind.
	m.Revoke("42:1")
	if conns := LoadConnections(); len(conns) != 0 {
		t.Fatalf("expected 0 persisted connections after revoke, got %d", len(conns))
	}
}

func TestAppCLIRequiresEnvironment(t *testing.T) {
	// Recovery also searches persisted connections; isolate those from any live
	// Feather session on the developer's machine.
	t.Setenv("AppData", t.TempDir())
	t.Setenv("FEATHER_APP_URL", "")
	t.Setenv("FEATHER_APP_TOKEN", "")

	err := CLI([]string{"list"})
	if err == nil || !contains(err.Error(), "no agent app connection") {
		t.Fatalf("expected 'no agent app connection' error, got %v", err)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 || (len(s) > 0 && len(substr) > 0 && s[:len(substr)] == substr || (len(s) > 1 && contains(s[1:], substr))))
}

func TestParseTargetMarksHandlesAndNames(t *testing.T) {
	var r Request

	parseTarget(&r, "3")
	if r.Mark != 3 || r.Handle != 0 || r.ElementID != "" {
		t.Fatalf("small int should be a mark: %+v", r)
	}

	r = Request{}
	parseTarget(&r, "hwnd:196742")
	if r.Handle != 196742 {
		t.Fatalf("hwnd: prefix should set Handle: %+v", r)
	}

	r = Request{}
	parseTarget(&r, "262198") // > 65535: a real HWND, not a mark
	if r.Handle != 262198 {
		t.Fatalf("large bare int should be a handle: %+v", r)
	}

	r = Request{}
	parseTarget(&r, "Save As")
	if r.ElementID != "Save As" || r.Mark != 0 || r.Handle != 0 {
		t.Fatalf("text should be an element id: %+v", r)
	}
}

func TestParseClickFlags(t *testing.T) {
	var r Request
	parseClickFlags(&r, []string{"--button", "right", "--clicks", "2"})
	if r.Button != "right" || r.Clicks != 2 {
		t.Fatalf("flags not parsed: %+v", r)
	}

	r = Request{}
	parseClickFlags(&r, []string{"--double", "--middle"})
	if r.Clicks != 2 || r.Button != "middle" {
		t.Fatalf("shorthand flags not parsed: %+v", r)
	}
}

func TestParseKeyCombo(t *testing.T) {
	mods, key := parseKeyCombo("Ctrl+S")
	if key != uintptr('S') || len(mods) != 1 || mods[0] != 0x11 {
		t.Fatalf("Ctrl+S: key=%x mods=%v", key, mods)
	}

	mods, key = parseKeyCombo("ctrl+shift+f5")
	if key != 0x74 || len(mods) != 2 {
		t.Fatalf("ctrl+shift+f5: key=%x mods=%v", key, mods)
	}

	if _, key = parseKeyCombo("enter"); key != 0x0D {
		t.Fatalf("enter: key=%x", key)
	}

	if _, key = parseKeyCombo("notakey"); key != 0 {
		t.Fatalf("unknown key should be 0, got %x", key)
	}
}

func TestFindElementResolution(t *testing.T) {
	inst := &instanceInternal{Instance: Instance{
		Elements: []UIElement{
			{Mark: 1, ID: "btnSave", Name: "Save", Handle: 111},
			{Mark: 2, ID: "edtName", Name: "File name:", Handle: 222},
		},
	}}

	if _, ok := findElement(inst, Request{Mark: 2}); !ok {
		t.Fatal("should resolve by mark")
	}
	if e, ok := findElement(inst, Request{Handle: 111}); !ok || e.Name != "Save" {
		t.Fatalf("should resolve by handle: %+v", e)
	}
	if e, ok := findElement(inst, Request{ElementID: "file name:"}); !ok || e.Mark != 2 {
		t.Fatalf("should resolve by name (folded): %+v", e)
	}
	if _, ok := findElement(inst, Request{Mark: 99}); ok {
		t.Fatal("unknown mark should not resolve")
	}
}

// TestFrameDoesNotBlockOnScopedLock proves the core responsiveness invariant:
// a frame request must complete even while a scoped action holds the instance
// lock (a hung app's inspect/exec must not freeze the frame stream).
func TestFrameDoesNotBlockOnScopedLock(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("owner1", "agent")

	o := m.owners["owner1"]
	o.mu.Lock()
	inst := &instanceInternal{Instance: Instance{ID: "a1", Owner: "owner1", Active: true}}
	inst.mu.Lock() // simulate a scoped action (inspect/exec) in flight
	o.instances["a1"] = inst
	o.active = "a1"
	o.order = []string{"a1"}
	o.mu.Unlock()

	done := make(chan struct{})
	go func() {
		// frame must not block on inst.mu; it will fail capture (no real
		// window) but must return promptly rather than deadlock.
		_, _ = m.Do(context.Background(), "owner1", Request{Action: "frame"})
		close(done)
	}()

	select {
	case <-done:
		inst.mu.Unlock()
	case <-time.After(2 * time.Second):
		t.Fatal("frame blocked behind the instance lock: sidebar would freeze")
	}
}

func TestChildSessionStatusQuery(t *testing.T) {
	status := GetChildSessionStatus()
	// On Windows, status.Message should not be empty
	if status.Message == "" {
		t.Fatal("expected non-empty child session status message")
	}

	m := NewManager()
	defer m.Close()
	m.Register("owner1", "agent")

	res, err := m.Do(context.Background(), "owner1", Request{Action: "session-status"})
	if err != nil {
		t.Fatalf("session-status failed: %v", err)
	}
	st, ok := res.(ChildSessionStatus)
	if !ok {
		t.Fatalf("expected ChildSessionStatus, got %T", res)
	}
	if st.Message != status.Message {
		t.Fatalf("status message mismatch: %q vs %q", st.Message, status.Message)
	}
}

func TestVirtualCursorAndMoveAction(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("owner1", "agent")

	o := m.owners["owner1"]
	o.mu.Lock()
	inst := &instanceInternal{Instance: Instance{ID: "a1", Owner: "owner1", Active: true}}
	o.instances["a1"] = inst
	o.active = "a1"
	o.order = []string{"a1"}
	o.mu.Unlock()

	// Test move without target window (targetHWND == 0)
	_, err := m.Do(context.Background(), "owner1", Request{Action: "move", X: 150, Y: 250})
	if err == nil {
		t.Fatal("expected error moving without window handle")
	}

	// Test click returning cursor coordinates
	o.mu.Lock()
	inst.targetHWND = 0 // simulated
	o.mu.Unlock()

	res, err := m.Do(context.Background(), "owner1", Request{Action: "click", Coordinates: true, X: 120, Y: 240})
	if err == nil {
		t.Fatal("expected error clicking without window handle")
	}
	_ = res
}
