package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func awaitRepoChange(t *testing.T, monitor repoChangeMonitor) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		changed, err := monitor.changed()
		if err != nil {
			t.Fatal(err)
		}
		if changed {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("filesystem mutation did not signal the repository monitor")
}

func TestRepoChangeMonitorWatchesWorktreeAndExternalGitDirectories(t *testing.T) {
	root, metadata := t.TempDir(), t.TempDir()
	gitDir := filepath.Join(metadata, "worktrees", "linked")
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, ".git"), "gitdir: "+gitDir+"\n")
	write(filepath.Join(gitDir, "commondir"), "../..\n")
	monitor, err := newRepoChangeMonitor(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(monitor.close)
	native := monitor.(*windowsRepoChangeMonitor)
	if len(native.handles) != 2 {
		t.Fatalf("linked worktree retained %d handles", len(native.handles))
	}
	if changed, err := monitor.changed(); changed || err != nil {
		t.Fatalf("new monitor = %v, %v", changed, err)
	}
	for _, path := range []string{filepath.Join(root, "source.txt"), filepath.Join(gitDir, "index"), filepath.Join(metadata, "packed-refs")} {
		write(path, "changed\n")
		awaitRepoChange(t, monitor)
	}
	// Repointing .git must replace the metadata monitor, without retaining the
	// old common-directory handle or missing future events in the new one.
	replacement := t.TempDir()
	write(filepath.Join(root, ".git"), "gitdir: "+replacement+"\n")
	awaitRepoChange(t, monitor)
	if _, ok := native.handles[repoPollKey(metadata)]; ok || len(native.handles) != 2 {
		t.Fatal("repointed worktree retained its old metadata monitor")
	}
	write(filepath.Join(replacement, "HEAD"), "ref: refs/heads/changed\n")
	awaitRepoChange(t, monitor)
	monitor.close()
	if len(native.handles) != 0 {
		t.Fatal("closed monitor retained directory handles")
	}
}
