package gui

import (
	"bytes"
	"testing"
)

// The taskbar button, Alt+Tab entry and window icons all come from this one
// file: Wails falls back to it when the exe resource is unavailable, and the
// page uses it as its favicon. An empty or non-PNG icon would silently leave
// a generic glyph in all three places.
func TestWindowIconIsEmbedded(t *testing.T) {
	if len(windowIcon) == 0 {
		t.Fatal("window icon is not embedded")
	}
	if !bytes.HasPrefix(windowIcon, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("window icon is not a PNG")
	}
	// The served favicon and the native window icon must be the same image;
	// two files that drift apart show two different feathers.
	served, err := assets.ReadFile("assets/icon.png")
	if err != nil {
		t.Fatalf("favicon is not embedded: %v", err)
	}
	if !bytes.Equal(windowIcon, served) {
		t.Fatal("window icon and favicon disagree")
	}
	if html, err := assets.ReadFile("assets/index.html"); err != nil {
		t.Fatalf("reading index.html: %v", err)
	} else if !bytes.Contains(html, []byte("/icon.png")) {
		t.Error("the page does not reference its favicon")
	}
}
