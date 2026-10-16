//go:build windows

package apphost

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Use a disposable interactive-desktop profile to stand in for the user's
// app. The private launches get no profile arguments: exercise the default.
func TestPrivateGitHubDesktopCoexistsWithDesktopInstance(t *testing.T) {
	executable := os.Getenv("FEATHER_GITHUB_DESKTOP")
	if executable == "" {
		t.Skip("set FEATHER_GITHUB_DESKTOP to an installed versioned executable")
	}
	for _, desktopFirst := range []bool{false, true} {
		name := "lab-first"
		if desktopFirst {
			name = "desktop-first"
		}
		t.Run(name, func(t *testing.T) {
			m := NewManager()
			defer m.Close()
			m.Register("lab", "lab")
			m.Register("other-lab", "other lab")
			m.Register("desktop", "desktop")
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			personalProfile := t.TempDir()
			launch := func(owner, mode string, args []string) Instance {
				t.Helper()
				res, err := m.Do(ctx, owner, Request{Action: "launch", Path: executable, Mode: mode, Args: args})
				if err != nil {
					t.Fatal(err)
				}
				app := res.(Instance)
				if _, err := m.Do(ctx, owner, Request{Action: "expect", App: app.ID, Target: "role:Button:Skip this step", Property: "enabled", Text: "true", TimeoutMs: 10000}); err != nil {
					t.Fatal(err)
				}
				return app
			}
			var lab, personal Instance
			if desktopFirst {
				personal = launch("desktop", "compatibility", []string{"--user-data-dir=" + personalProfile})
				lab = launch("lab", "isolated", nil)
			} else {
				lab = launch("lab", "isolated", nil)
				personal = launch("desktop", "compatibility", []string{"--user-data-dir=" + personalProfile})
			}
			other := launch("other-lab", "isolated", nil)
			profile := m.owners["lab"].instances[lab.ID].desktop.profile
			otherProfile := m.owners["other-lab"].instances[other.ID].desktop.profile
			if !lab.TemporaryProfile || !other.TemporaryProfile || personal.TemporaryProfile || profile == "" || profile == otherProfile || profile == personalProfile || lab.PID == personal.PID || lab.PID == other.PID {
				t.Fatalf("launches shared profile/process: lab=%+v other=%+v desktop=%+v profiles=%q,%q", lab, other, personal, profile, otherProfile)
			}
			if windowHandles()[nativeHandle(lab.HWND)] || !windowHandles()[nativeHandle(personal.HWND)] {
				t.Fatal("instances are not on their intended desktops")
			}
			// Both windows must accept input and change their own UI independently.
			for _, test := range []struct {
				owner string
				app   Instance
			}{{"lab", lab}, {"desktop", personal}} {
				res, err := m.Do(ctx, test.owner, Request{Action: "flow", App: test.app.ID, Steps: []Request{
					{Action: "invoke", Target: "role:Button:Skip this step", Via: "input"},
					{Action: "expect", Target: "role:Text:Configure Git", Text: "Configure Git", TimeoutMs: 10000},
				}})
				if err != nil || res.(map[string]any)["status"] != "complete" {
					t.Fatalf("%s couldn't be used: %+v %v", test.owner, res, err)
				}
			}
			if _, err := m.Do(ctx, "lab", Request{Action: "close", App: lab.ID}); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				m.Instances() // Reap the app only after its own windows/processes exit.
				if _, err := os.Stat(profile); os.IsNotExist(err) {
					break
				}
				time.Sleep(25 * time.Millisecond)
			}
			if _, err := os.Stat(profile); !os.IsNotExist(err) {
				t.Fatalf("temporary profile not removed: %v", err)
			}
			if !isWindowAlive(nativeHandle(personal.HWND), personal.PID) || !isWindowAlive(nativeHandle(other.HWND), other.PID) {
				t.Fatal("closing one Lab app closed another instance")
			}
			if _, err := m.Do(ctx, "desktop", Request{Action: "expect", App: personal.ID, Target: "role:Text:Configure Git", Text: "Configure Git"}); err != nil {
				t.Fatal(err)
			}
			m.Close()
			if _, err := os.Stat(otherProfile); !os.IsNotExist(err) {
				t.Fatalf("session close leaked profile: %v", err)
			}
			if _, err := os.Stat(personalProfile); err != nil {
				t.Fatalf("explicit profile was removed: %v", err)
			}
		})
	}
}

func TestPrivateFailedChromiumLaunchRemovesProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMP", root)
	t.Setenv("TEMP", root)
	dir := t.TempDir()
	path := filepath.Join(dir, "invalid-app.exe")
	for _, name := range []string{"invalid-app.exe", "resources.pak", "icudtl.dat"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := startHostedApp(path, nil, "isolated"); err == nil {
		t.Fatal("invalid executable unexpectedly launched")
	}
	profiles, err := filepath.Glob(filepath.Join(root, "feather-app-profile-*"))
	if err != nil || len(profiles) != 0 {
		t.Fatalf("failed launch leaked profiles: %v %v", profiles, err)
	}
}
