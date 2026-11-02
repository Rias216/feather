package apphost

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSavedAppLimitIncludesConcurrentLaunches(t *testing.T) {
	s := &sessionLease{}
	for i := 0; i < 63; i++ {
		s.meta.Apps = append(s.meta.Apps, SavedApp{ID: storageID(), Path: "existing.exe"})
	}
	var accepted atomic.Int32
	var group sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		group.Go(func() {
			<-start
			if _, err := s.reserveApp("new.exe", nil, "", nil); err == nil {
				accepted.Add(1)
			}
		})
	}
	close(start)
	group.Wait()
	if got := accepted.Load(); got != 1 {
		t.Fatalf("accepted %d pending apps into one remaining slot", got)
	}
}

func TestStoppedAppProfileCanBeReusedAtLimit(t *testing.T) {
	s := &sessionLease{}
	for i := 0; i < 64; i++ {
		s.meta.Apps = append(s.meta.Apps, SavedApp{ID: storageID(), Path: "app.exe"})
	}
	s.meta.Apps[0].Stopped = true
	app, err := s.reserveApp("app.exe", nil, "", nil)
	if err != nil || app.ID != s.meta.Apps[0].ID {
		t.Fatalf("profile not reused: %+v %v", app, err)
	}
	if _, err := s.reserveApp("app.exe", nil, "", nil); err == nil {
		t.Fatal("concurrent launch reused the same mutable profile")
	}
	s.releaseApp(app.ID)
	if _, err := s.reserveApp("app.exe", nil, "", nil); err != nil {
		t.Fatal("failed launch did not release its reservation:", err)
	}
}

func TestAwaitRetiredSessionHonorsCompletionAndCancellation(t *testing.T) {
	o := &owner{}
	s := &sessionLease{closed: make(chan struct{}), lock: io.NopCloser(strings.NewReader(""))}
	o.trackSessionStop(&instanceInternal{Instance: Instance{Kind: "desktop", SessionID: "session"}, saved: s})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := o.awaitSessionStop(ctx, "session"); err == nil {
		t.Fatal("wait ignored cancellation")
	}
	done := make(chan error, 1)
	go func() { done <- o.awaitSessionStop(context.Background(), "session") }()
	select {
	case <-done:
		t.Fatal("wait completed before profile handles were released")
	case <-time.After(10 * time.Millisecond):
	}
	s.close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("wait did not finish after teardown")
	}
	if len(o.stopping) != 0 {
		t.Fatal("completed teardown retained")
	}
}

func TestNativeControlClasses(t *testing.T) {
	for input, want := range map[string]string{"Edit": "edit", "WindowsForms10.EDIT.app.0.141b42a_r6_ad1": "edit", "WindowsForms10.BUTTON.app.0.abc": "button", "CustomEditor": "customeditor"} {
		if got := nativeControlClass(input); got != want {
			t.Errorf("%q: %q != %q", input, got, want)
		}
	}
}

func TestSavedSessionLibraryLifecycle(t *testing.T) {
	t.Setenv("FEATHER_APP_SESSIONS_DIR", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := openSavedSession("", "Library audit", 1280, 800)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	m := NewManager()
	defer m.Close()
	m.Register("audit", "Audit")
	ctx := context.Background()
	value, err := m.Do(ctx, "audit", Request{Action: "sessions"})
	if err != nil || len(value.([]SavedSession)) != 1 || !value.([]SavedSession)[0].Running {
		t.Fatalf("running session inventory: %+v %v", value, err)
	}
	if _, err := m.Do(ctx, "audit", Request{Action: "delete-session", SessionID: s.meta.ID, Confirm: true}); err == nil {
		t.Fatal("deleted a locked session")
	}
	s.close()
	if _, err := m.Do(ctx, "audit", Request{Action: "rename-session", SessionID: s.meta.ID, Name: "Renamed library"}); err != nil {
		t.Fatal(err)
	}
	if meta, err := readSavedSession(s.dir); err != nil || meta.Name != "Renamed library" {
		t.Fatalf("offline rename: %+v %v", meta, err)
	}
	if _, err := m.Do(ctx, "audit", Request{Action: "delete-session", SessionID: s.meta.ID}); err == nil {
		t.Fatal("deleted saved files without confirmation")
	}
	if _, err := m.Do(ctx, "audit", Request{Action: "delete-session", SessionID: s.meta.ID, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.dir); !os.IsNotExist(err) {
		t.Fatal("confirmed deletion retained storage:", err)
	}
	value, err = m.Do(ctx, "audit", Request{Action: "sessions"})
	if err != nil || len(value.([]SavedSession)) != 0 {
		t.Fatalf("deleted session remains in inventory: %+v %v", value, err)
	}
}

func TestSavedSessionCanReadEveryConfigurationItWrites(t *testing.T) {
	t.Setenv("FEATHER_APP_SESSIONS_DIR", t.TempDir())
	s, err := openSavedSession("", "Large saved desktop", 1280, 800)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	// 64 individually valid Windows command lines exceed the old 1 MiB read
	// limit. The writer used to succeed, leaving a session that disappeared
	// from the library and could never be resumed.
	for i := 0; i < 64; i++ {
		s.meta.Apps = append(s.meta.Apps, SavedApp{ID: storageID(), Path: "app.exe", Args: []string{strings.Repeat("x", 30000)}})
	}
	if err := s.write(); err != nil {
		t.Fatal(err)
	}
	meta, err := readSavedSession(s.dir)
	if err != nil || len(meta.Apps) != 64 || len(meta.Apps[63].Args[0]) != 30000 {
		t.Fatalf("writer produced an unreadable manifest: apps=%d error=%v", len(meta.Apps), err)
	}
}

func TestSavedSessionRejectsTrailingJSON(t *testing.T) {
	t.Setenv("FEATHER_APP_SESSIONS_DIR", t.TempDir())
	s, err := openSavedSession("", "Strict manifest", 1280, 800)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	raw, err := json.Marshal(s.meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, "session.json"), append(raw, []byte(`{}`)...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSavedSession(s.dir); err == nil {
		t.Fatal("silently accepted a truncated/concatenated manifest")
	}
}

func TestSavedSessionRejectsOversizedConfigurationBeforeLaunching(t *testing.T) {
	s := &sessionLease{}
	large := strings.Repeat("x", savedSessionManifestLimit/2)
	if _, err := s.reserveApp("first.exe", []string{large}, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reserveApp("second.exe", []string{large}, "", nil); err == nil {
		t.Fatal("concurrent reservations exceeded the manifest size limit")
	}
	if len(s.launching) != 1 {
		t.Fatal("failed reservation was retained")
	}
}

func TestSavedSessionOversizedWritePreservesLastManifest(t *testing.T) {
	t.Setenv("FEATHER_APP_SESSIONS_DIR", t.TempDir())
	s, err := openSavedSession("", "Last good save", 1280, 800)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	s.meta.Apps = []SavedApp{{ID: storageID(), Path: "app.exe", Args: []string{strings.Repeat("x", savedSessionManifestLimit)}}}
	if err := s.write(); err == nil {
		t.Fatal("oversized manifest replaced the last good save")
	}
	meta, err := readSavedSession(s.dir)
	if err != nil || meta.Name != "Last good save" || len(meta.Apps) != 0 {
		t.Fatalf("last good manifest lost: apps=%d error=%v", len(meta.Apps), err)
	}
}
