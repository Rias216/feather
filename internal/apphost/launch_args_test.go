package apphost

import (
	"reflect"
	"testing"
)

func TestNativeLaunchKeepsChromiumRenderingWithoutReplacingUserOptions(t *testing.T) {
	args := []string{"--user-data-dir=C:/qa/profile", "--force-renderer-accessibility=complete", "--", "https://example.test"}
	original := append([]string(nil), args...)
	got := nativeLaunchArgs("C:/Program Files/Google/Chrome/Application/CHROME.exe", args)
	want := append([]string{"--disable-backgrounding-occluded-windows"}, original...)
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(args, original) {
		t.Fatalf("launch options changed: got %v, source %v", got, args)
	}
	for _, path := range []string{"notepad.exe", "custom-editor.exe"} {
		if !reflect.DeepEqual(nativeLaunchArgs(path, args), args) {
			t.Fatalf("injected Chromium options into %s", path)
		}
	}
}

func TestNativeDockRejectsZeroSizeBeforeChangingWindow(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("dock-validation", "tester")
	o := m.owners["dock-validation"]
	inst := &instanceInternal{Instance: Instance{ID: "a1"}}
	o.instances[inst.ID], o.active, o.order = inst, inst.ID, []string{inst.ID}
	for _, size := range [][2]int{{0, 0}, {0, 400}, {500, -1}} {
		if _, err := m.doRegistry(t.Context(), o, o.id, Request{Action: "dock", Width: size[0], Height: size[1]}); err == nil || inst.Docked {
			t.Fatalf("invalid dock changed window: size=%v err=%v", size, err)
		}
	}
}

func TestNativeProviderErrorsAlwaysDescribeFailure(t *testing.T) {
	if got := (&nativeError{Code: "stale_reference"}).Error(); got == "" {
		t.Fatal("provider failure has no description")
	}
}
