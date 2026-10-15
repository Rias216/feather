package main

import "testing"

func TestDetachRequested(t *testing.T) {
	t.Setenv(detachedEnv, "")
	if !detachRequested(true) {
		t.Error("window mode should detach")
	}
	if detachRequested(false) {
		t.Error("terminal mode must stay attached to its console")
	}

	// The sentinel opts back into the old blocking behaviour, and whatever
	// set it — a script waiting on the process, a test — owns that choice.
	t.Setenv(detachedEnv, "1")
	if detachRequested(true) {
		t.Errorf("%s=1 should keep window mode attached", detachedEnv)
	}
}
