//go:build windows

package apphost

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPrivateChromiumProfilesStayPrivate(t *testing.T) {
	var previous string
	for i := 0; i < 2; i++ {
		container, err := createPrivateWorkspace()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(container.close)
		args := []string{"--no-first-run", "--"}
		original := append([]string(nil), args...)
		got, err := container.launchArgs("DiscordCanary.exe", args)
		if err != nil || len(got) != len(args)+3 || !reflect.DeepEqual(got[1:3], []string{"--no-stdio-init", "--multi-instance"}) {
			t.Fatal(got, err)
		}
		profile := strings.TrimPrefix(got[0], "--user-data-dir=")
		if profile == previous || profile != filepath.Join(container.state, "Chromium") || !reflect.DeepEqual(args, original) {
			t.Fatal("profile is not private to the isolated app", profile, previous)
		}
		if info, err := os.Stat(profile); err != nil || !info.IsDir() {
			t.Fatal("private profile missing", err)
		}
		previous = profile
		for _, override := range [][]string{{"--user-data-dir=host"}, {"--user-data-dir", "host"}, {"--user-data-dir="}} {
			if _, err := container.launchArgs("DiscordCanary.exe", override); err == nil {
				t.Fatal("host profile override accepted", override)
			}
		}
	}
}
