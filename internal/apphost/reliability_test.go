package apphost

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCLIWriteIsNeverReplayed(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	var writes atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writes.Add(1) // Model an action applied before its provider reports failure.
		http.Error(w, "provider disconnected after applying action", 500)
	}))
	defer s.Close()
	writeConnectionFile("old-recovery-candidate", s.URL, "test-token")
	t.Setenv("FEATHER_APP_URL", s.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test-token")
	if err := CLI([]string{"type", "hello"}); err == nil {
		t.Fatal("expected provider failure")
	}
	if n := writes.Load(); n != 1 {
		t.Fatalf("write delivered %d times", n)
	}
}

func TestManagersDoNotRemoveEachOthersCredentials(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	one, two := NewManager(), NewManager()
	defer one.Close()
	defer two.Close()
	one.Register("same-owner-id", "one")
	two.Register("same-owner-id", "two")
	if n := len(LoadConnections()); n != 2 {
		t.Fatalf("connections = %d", n)
	}
	one.Revoke("same-owner-id")
	connections := LoadConnections()
	if len(connections) != 1 || connections[0].URL != two.URL {
		t.Fatal("revoking one manager destroyed another's credentials")
	}
}

func TestQueuedNativeActionHonorsDeadline(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("queue-deadline", "tester")
	o := m.owners["queue-deadline"]
	inst := &instanceInternal{Instance: Instance{ID: "a1"}}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	o.instances["a1"] = inst
	o.active = "a1"
	o.order = []string{"a1"}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := m.Do(ctx, "queue-deadline", Request{Action: "inspect"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("queued result: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("queue ignored caller deadline")
	}
}

func TestDuplicateNamesRequireExactReferences(t *testing.T) {
	inst := &instanceInternal{Instance: Instance{Elements: []UIElement{
		{Ref: "ref:a:1", Name: "Open", Mark: 1, Handle: 100},
		{Ref: "ref:a:2", Name: "Open", Mark: 2, Handle: 100},
	}}}
	for _, req := range []Request{{ElementID: "Open"}, {Handle: 100}} {
		if _, ok := findElement(inst, req); ok {
			t.Fatal("ambiguous target resolved to an arbitrary control")
		}
	}
	e, ok := findElement(inst, Request{Ref: "ref:a:2"})
	if !ok || e.Mark != 2 {
		t.Fatal("exact virtual control ref did not resolve")
	}
}
