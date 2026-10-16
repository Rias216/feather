package apphost

import (
	"context"
	"testing"
	"time"
)

func TestGracefulCloseRetainsAppAndControlsUntilWindowExits(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("close-owner", "tester")
	o := m.owners["close-owner"]
	inst := &instanceInternal{Instance: Instance{ID: "a1", Owner: o.id, Elements: []UIElement{{Name: "Save"}}}}
	o.instances[inst.ID], o.active, o.order = inst, inst.ID, []string{inst.ID}
	started := time.Now()
	result, err := m.Do(context.Background(), o.id, Request{Action: "close", App: inst.ID})
	if err != nil || result.(map[string]any)["closing"] != inst.ID {
		t.Fatalf("close reply: %v %v", result, err)
	}
	if time.Since(started) > time.Second {
		t.Fatal("graceful close blocked waiting for application decisions")
	}
	if inst.retired.Load() || o.instances[inst.ID] != inst || len(inst.Elements) == 0 {
		t.Fatal("graceful close retired the app or discarded its modal controls")
	}
	list := m.Instances()
	if len(list) != 1 || !list[0].Closing || !list[0].Active {
		t.Fatalf("closing app missing from published snapshot: %+v", list)
	}
	if _, err := m.Do(context.Background(), o.id, Request{Action: "cancel-close", App: inst.ID}); err != nil {
		t.Fatal(err)
	}
	if inst.Closing || inst.retired.Load() || o.instances[inst.ID] != inst {
		t.Fatal("cancelling a close did not preserve usable ownership")
	}
}

func TestForceCloseRequiresAcknowledgementAndOwnedProcess(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("force-owner", "tester")
	o := m.owners["force-owner"]
	inst := &instanceInternal{Instance: Instance{ID: "a1", Owner: o.id}}
	o.instances[inst.ID], o.active, o.order = inst, inst.ID, []string{inst.ID}
	for _, confirmed := range []bool{false, true} {
		if _, err := m.Do(context.Background(), o.id, Request{Action: "force-close", App: inst.ID, Confirm: confirmed}); err == nil {
			t.Fatalf("force close accepted attached process (confirmed=%v)", confirmed)
		}
		if inst.retired.Load() || o.instances[inst.ID] != inst {
			t.Fatal("rejected force close changed app ownership")
		}
	}
}
