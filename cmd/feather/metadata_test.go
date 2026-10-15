package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Task Manager names the process from the exe's FileDescription and shows the
// exe's first icon beside it; the taskbar button shows the window icon. All
// three come from the files below, and a generic name or a missing icon is
// invisible until someone looks at the desktop, so pin them here.
func TestWindowsAppMetadata(t *testing.T) {
	raw, err := os.ReadFile("versioninfo.json")
	if err != nil {
		t.Fatalf("reading versioninfo.json: %v", err)
	}
	var info struct {
		StringFileInfo map[string]string `json:"StringFileInfo"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatalf("parsing versioninfo.json: %v", err)
	}
	table := info.StringFileInfo
	for key, want := range map[string]string{
		"FileDescription":  "feather",
		"ProductName":      "feather",
		"OriginalFilename": "feather.exe",
		"InternalName":     "feather.exe",
	} {
		if table[key] != want {
			t.Errorf("%s = %q, want %q", key, table[key], want)
		}
	}

	// feather.rc is what windres compiles into resource.syso. Wails loads
	// window icon 3 from the exe; Explorer and Task Manager show icon 1.
	rc, err := os.ReadFile("feather.rc")
	if err != nil {
		t.Fatalf("reading feather.rc: %v", err)
	}
	for _, want := range []string{`1 ICON "icon.ico"`, `3 ICON "icon.ico"`, `"feather"`} {
		if !strings.Contains(string(rc), want) {
			t.Errorf("feather.rc is missing %s", want)
		}
	}

	ico, err := os.ReadFile("icon.ico")
	if err != nil {
		t.Fatalf("reading icon.ico: %v", err)
	}
	if !bytes.HasPrefix(ico, []byte{0x00, 0x00, 0x01, 0x00}) {
		t.Error("icon.ico is not an ICO file")
	}

	syso, err := os.ReadFile("resource.syso")
	if err != nil {
		t.Fatalf("reading resource.syso: %v", err)
	}
	// A version-info-only resource is under a kilobyte; with the icon it is
	// tens of kilobytes, and the PNG-compressed icon entries are visible.
	if len(syso) < 8192 || !bytes.Contains(syso, []byte("\x89PNG")[:4]) {
		t.Error("resource.syso has no embedded icon; rebuild it with windres from feather.rc")
	}
}
