package apphost

import (
	"os"
	"path/filepath"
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
	for _, path := range []string{"Discord.exe", "DiscordCanary.exe", "DiscordPTB.exe"} {
		got := nativeLaunchArgs(path, nil)
		if !reflect.DeepEqual(got, []string{"--disable-backgrounding-occluded-windows", "--force-renderer-accessibility"}) {
			t.Fatalf("Discord accessibility/rendering missing: %s %v", path, got)
		}
	}
}

func TestNativeLaunchDetectsUnnamedElectronRuntime(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "custom-app.exe")
	for _, name := range []string{"custom-app.exe", "resources.pak", "icudtl.dat"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if got := nativeLaunchArgs(path, []string{"--my-option"}); len(got) != 3 || got[2] != "--my-option" {
		t.Fatalf("unknown Electron app didn't get accessibility options: %v", got)
	}
}

func TestNativeLaunchResolvesInstalledSquirrelRuntime(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "custom-app.exe")
	for _, name := range []string{"custom-app.exe", "Update.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, version := range []string{"3.9.0", "3.10.0", "9.0.0", "4.0.0-beta", "unrelated"} {
		runtimeDir := filepath.Join(dir, "app-"+version)
		if err := os.Mkdir(runtimeDir, 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"custom-app.exe", "resources.pak", "icudtl.dat"} {
			if version == "9.0.0" && name == "icudtl.dat" {
				continue // Incomplete update must not displace a usable runtime.
			}
			if err := os.WriteFile(filepath.Join(runtimeDir, name), nil, 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := filepath.Join(dir, "app-3.10.0", "custom-app.exe")
	if got := nativeLaunchPath(stub, "isolated"); got != want {
		t.Fatalf("wrong runtime: %q, want %q", got, want)
	}
	if got := nativeLaunchArgs(want, []string{"--user-data-dir=qa"}); len(got) != 3 {
		t.Fatalf("resolved runtime lost accessibility flags or arguments: %v", got)
	}
	for _, mode := range []string{"compatibility", ""} {
		if got := nativeLaunchPath(stub, mode); got != stub {
			t.Fatalf("changed explicit launcher behavior in %q: %s", mode, got)
		}
	}
	if got := nativeLaunchPath(want, "isolated"); got != want {
		t.Fatal("explicit versioned path changed")
	}
	os.Remove(filepath.Join(dir, "Update.exe"))
	if got := nativeLaunchPath(stub, "isolated"); got != stub {
		t.Fatal("unrelated sibling directories redirected launch")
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
