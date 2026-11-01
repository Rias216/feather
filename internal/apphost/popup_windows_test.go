//go:build windows

package apphost

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPrivateOwnedPopupClickRoutesToPopupChild(t *testing.T) {
	fixture := os.Getenv("FEATHER_POPUP_FIXTURE")
	if fixture == "" {
		t.Skip("set FEATHER_POPUP_FIXTURE to scripts/fixtures/popup-controls.cpp build")
	}
	m := NewManager()
	defer m.Close()
	m.Register("popups", "test")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	v, err := m.Do(ctx, "popups", Request{Action: "launch", Path: fixture})
	if err != nil {
		t.Fatal(err)
	}
	id := v.(Instance).ID
	for _, req := range []Request{
		{Action: "flow", App: id, Steps: []Request{{Action: "invoke", Target: "id:101", Via: "input"}, {Action: "expect", Target: "id:104", Text: "Ready"}}},
		{Action: "click", App: id, X: 50, Y: 90, Coordinates: true},
		{Action: "expect", App: id, Target: "id:104", Text: "Popup applied once"},
	} {
		proof, err := m.Do(ctx, "popups", req)
		if err != nil {
			t.Fatal(req.Action, err)
		}
		if req.Action == "flow" && proof.(map[string]any)["status"] != "complete" {
			t.Fatal("popup flow stopped", proof)
		}
	}
}

func TestPrivateProfileContainsStandardSaveLocations(t *testing.T) {
	w, err := createPrivateWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	for _, name := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Videos"} {
		if info, err := w.data.Stat("Profile/" + name); err != nil || !info.IsDir() {
			t.Fatalf("missing private save location %s: %v", name, err)
		}
	}
}
