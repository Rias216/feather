package apphost

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPrivateLaunchProfilesAreUniqueAndPrecedePositionalArgs(t *testing.T) {
	args := []string{"--", "--user-data-dir=not-a-switch"}
	original := append([]string(nil), args...)
	var previous string
	for i := 0; i < 2; i++ {
		got, profile, err := privateLaunchArgs("chrome.exe", args, "isolated")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(profile) })
		if profile == "" || profile == previous || !filepath.IsAbs(profile) {
			t.Fatalf("profile isn't private to this launch: %q, previous %q", profile, previous)
		}
		if info, err := os.Stat(profile); err != nil || !info.IsDir() {
			t.Fatalf("profile directory missing: %v", err)
		}
		if !reflect.DeepEqual(got, append([]string{"--user-data-dir=" + profile}, original...)) || !reflect.DeepEqual(args, original) {
			t.Fatalf("launch arguments changed: got %v, source %v", got, args)
		}
		previous = profile
	}
}

func TestPrivateLaunchKeepsExplicitProfilesAndCompatibility(t *testing.T) {
	for _, args := range [][]string{{"--user-data-dir=custom profile"}, {"--user-data-dir", "custom profile"}} {
		got, owned, err := privateLaunchArgs("chrome.exe", args, "isolated")
		if err != nil || owned != "" || !reflect.DeepEqual(got, args) {
			t.Fatalf("explicit profile changed or acquired: %v %q %v", got, owned, err)
		}
	}
	for _, test := range []struct{ path, mode string }{{"chrome.exe", "compatibility"}, {"notepad.exe", "isolated"}} {
		args := []string{"--custom-option"}
		got, owned, err := privateLaunchArgs(test.path, args, test.mode)
		if err != nil || owned != "" || !reflect.DeepEqual(got, args) {
			t.Fatalf("unrelated launch changed: %v %q %v", got, owned, err)
		}
	}
	for _, args := range [][]string{{"--user-data-dir="}, {"--user-data-dir"}, {"--user-data-dir", ""}, {"--user-data-dir", "--other"}} {
		if _, profile, err := privateLaunchArgs("chrome.exe", args, "isolated"); err == nil || profile != "" {
			t.Fatalf("empty profile could fall back to user's profile: %v %q %v", args, profile, err)
		}
	}
}

func TestPrivateLaunchDetectsSquirrelElectronProfile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"GitHubDesktop.exe", "Update.exe", "app-3.6.6"} {
		if name == "app-3.6.6" {
			if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"GitHubDesktop.exe", "resources.pak", "icudtl.dat"} {
		if err := os.WriteFile(filepath.Join(dir, "app-3.6.6", name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	path := nativeLaunchPath(filepath.Join(dir, "GitHubDesktop.exe"), "isolated")
	_, profile, err := privateLaunchArgs(path, nil, "isolated")
	if err != nil {
		t.Fatal(err)
	}
	if profile == "" {
		t.Fatal("resolved Electron app didn't get a private profile")
	}
	t.Cleanup(func() { _ = os.RemoveAll(profile) })
}
