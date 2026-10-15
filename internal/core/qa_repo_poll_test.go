package core

import (
	"bytes"
	"fmt"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/tiling"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQARepoPollingInvocations(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	proxy := os.Getenv("FEATHER_TEST_GIT_PROXY_DIR")
	if proxy == "" {
		t.Skip("set FEATHER_TEST_GIT_PROXY_DIR")
	}
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command(realGit, append([]string{"-C", root}, args...)...)
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v %s", args, err, data)
		}
	}
	git("init", "-q", "--initial-branch=main")
	git("config", "user.name", "Feather fixture")
	git("config", "user.email", "feather@example.invalid")
	git("config", "core.autocrlf", "false")
	git("config", "commit.gpgsign", "false")
	git("config", "core.hooksPath", filepath.Join(root, "no-hooks"))
	for i := 0; i < 40; i++ {
		os.WriteFile(filepath.Join(root, fmt.Sprintf("file%d.txt", i)), []byte(strings.Repeat("initial contents\n", 100)), 0600)
	}
	git("add", ".")
	git("commit", "-qm", "initial")
	for i := 0; i < 40; i++ {
		os.WriteFile(filepath.Join(root, fmt.Sprintf("file%d.txt", i)), []byte(strings.Repeat("changed contents\n", 120)), 0600)
		if i < 20 {
			git("add", fmt.Sprintf("file%d.txt", i))
		}
	}
	t.Setenv("PATH", proxy+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FEATHER_TEST_REAL_GIT", realGit)
	for _, count := range []int{1, 4, 8} {
		log := filepath.Join(t.TempDir(), "git.jsonl")
		t.Setenv("FEATHER_TEST_GIT_LOG", log)
		n := NewNotifier()
		w := &Sessions{cfg: config.Defaults(), notifier: n}
		for i := 0; i < count; i++ {
			w.list = append(w.list, &Session{Cfg: w.cfg, sessions: w, cwd: root, Sidebar: true, notifier: n})
		}
		started := time.Now()
		for _, s := range w.list {
			s.readTree()
		}
		deadline := time.Now().Add(10 * time.Second)
		for {
			ready := true
			for _, s := range w.list {
				status := s.Repo()
				if !status.Git {
					ready = false
				}
				if status.Err != "" {
					t.Fatal(status.Err)
				}
			}
			if ready {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("poll timed out")
			}
			time.Sleep(time.Millisecond)
		}
		elapsed := time.Since(started)
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("REPO_POLL sessions=%d git_commands=%d elapsed=%s\n", count, bytes.Count(data, []byte{'\n'}), elapsed)
	}
}

// Opt-in live process-count fixture. Each mode uses the same real Git repository
// workload and one-second display ticks; the baseline disables only monitoring.
func TestQARepoPollingNotifications(t *testing.T) {
	proxy := os.Getenv("FEATHER_TEST_GIT_PROXY_DIR")
	if proxy == "" {
		t.Skip("set FEATHER_TEST_GIT_PROXY_DIR")
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"polling", "notifications"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command(realGit, append([]string{"-C", root}, args...)...)
				if data, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %v %s", args, err, data)
				}
			}
			git("init", "-q", "--initial-branch=main")
			git("config", "user.name", "Feather fixture")
			git("config", "user.email", "feather@example.invalid")
			git("config", "core.autocrlf", "false")
			git("config", "commit.gpgsign", "false")
			git("config", "core.hooksPath", filepath.Join(root, "no-hooks"))
			for i := 0; i < 40; i++ {
				if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("file%d.txt", i)), []byte("original\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			git("add", ".")
			git("commit", "-qm", "initial")
			for i := 0; i < 40; i++ {
				if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("file%d.txt", i)), []byte("changed\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if i < 20 {
					git("add", fmt.Sprintf("file%d.txt", i))
				}
			}
			log := filepath.Join(t.TempDir(), "git.jsonl")
			t.Setenv("FEATHER_TEST_GIT_LOG", log)
			t.Setenv("PATH", proxy+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("FEATHER_TEST_REAL_GIT", realGit)
			n := NewNotifier()
			w := &Sessions{cfg: config.Defaults(), notifier: n}
			t.Cleanup(w.repoPolls.close)
			if mode == "polling" {
				w.repoPolls.watch = func(string) (repoChangeMonitor, error) { return nil, nil }
			}
			for i := 0; i < 8; i++ {
				s := &Session{Cfg: w.cfg, sessions: w, cwd: root, Sidebar: true, notifier: n}
				s.Panes = []*Pane{{ID: 1}}
				s.states = map[tiling.ID]*workState{1: {state: "running"}}
				w.list = append(w.list, s)
			}
			started := time.Now()
			tick := func() {
				for _, s := range w.list {
					s.readTree()
				}
			}
			tick()
			awaitRepoPoll(t, &w.repoPolls, root)
			for second := 1; second < 14; second++ {
				time.Sleep(time.Until(started.Add(time.Duration(second) * time.Second)))
				tick()
				awaitRepoPoll(t, &w.repoPolls, root)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("REPO_NOTIFY mode=%s sessions=8 unchanged_seconds=14 git_commands=%d\n", mode, bytes.Count(data, []byte{'\n'}))
			time.Sleep(time.Until(started.Add(14 * time.Second)))
			mutation := time.Now()
			if err := os.WriteFile(filepath.Join(root, "file39.txt"), []byte("one\ntwo\nthree\n"), 0600); err != nil {
				t.Fatal(err)
			}
			for {
				tick()
				status := w.list[0].Repo()
				ready := false
				for _, file := range status.Files {
					if file.Path == "file39.txt" && file.WorkingStats.Known && file.WorkingStats.Added == 3 {
						ready = true
					}
				}
				if ready {
					break
				}
				if time.Since(mutation) > 5*time.Second {
					t.Fatal("mutation did not refresh")
				}
				time.Sleep(10 * time.Millisecond)
			}
			fmt.Printf("REPO_NOTIFY mode=%s mutation_to_refresh=%s\n", mode, time.Since(mutation))
		})
	}
}
