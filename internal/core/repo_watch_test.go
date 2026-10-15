package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/repo"
)

type testRepoChangeMonitor struct {
	dirty  bool
	err    error
	closed int
}

func (m *testRepoChangeMonitor) changed() (bool, error) {
	dirty := m.dirty
	m.dirty = false
	return dirty, m.err
}
func (m *testRepoChangeMonitor) close() { m.closed++ }

func TestRepoPollNotificationsGateBusyReadsAndKeepFallback(t *testing.T) {
	root := pollRoot(t)
	w := pollSessions(t, root, root)
	monitor := &testRepoChangeMonitor{}
	watchCalls := 0
	w.repoPolls.watch = func(string) (repoChangeMonitor, error) {
		watchCalls++
		return monitor, nil
	}
	var reads atomic.Int32
	w.repoPolls.read = func(_ context.Context, dir string) repo.Status {
		reads.Add(1)
		return repo.Status{Git: true, Root: dir}
	}
	w.repoPolls.request(root, treeBusy, w.notifier)
	awaitRepoPoll(t, &w.repoPolls, root)
	if watchCalls != 1 || reads.Load() != 1 {
		t.Fatal("initial notification setup did not share one initial read")
	}
	expireRepoPoll(&w.repoPolls, root, 3*time.Second)
	w.repoPolls.request(root, treeBusy, w.notifier)
	w.repoPolls.request(root, treeBusy, w.notifier)
	if reads.Load() != 1 {
		t.Fatal("unchanged busy worktree ignored notification gating")
	}
	monitor.dirty = true
	// Notifications also wake quiet repos, retaining the two-second throttle.
	expireRepoPoll(&w.repoPolls, root, time.Second)
	w.repoPolls.request(root, treeQuiet, w.notifier)
	if reads.Load() != 1 {
		t.Fatal("notification bypassed the minimum refresh interval")
	}
	expireRepoPoll(&w.repoPolls, root, 3*time.Second)
	w.repoPolls.request(root, treeQuiet, w.notifier)
	awaitRepoPoll(t, &w.repoPolls, root)
	if reads.Load() != 2 {
		t.Fatal("throttled notification was lost")
	}
	expireRepoPoll(&w.repoPolls, root, treeQuiet+time.Second)
	w.repoPolls.request(root, treeBusy, w.notifier)
	awaitRepoPoll(t, &w.repoPolls, root)
	if reads.Load() != 3 {
		t.Fatal("notification gating removed fallback polling")
	}
	w.repoPolls.close()
	if monitor.closed != 1 {
		t.Fatalf("monitor closed %d times", monitor.closed)
	}
}

func TestRepoPollNotificationFailureAndPruningReleaseHandles(t *testing.T) {
	root := pollRoot(t)
	w := pollSessions(t, root)
	monitor := &testRepoChangeMonitor{}
	watchCalls := 0
	w.repoPolls.watch = func(string) (repoChangeMonitor, error) {
		watchCalls++
		if watchCalls > 1 {
			return nil, errors.New("unsupported filesystem")
		}
		return monitor, nil
	}
	var reads atomic.Int32
	w.repoPolls.read = func(_ context.Context, dir string) repo.Status {
		reads.Add(1)
		return repo.Status{Git: true, Root: dir}
	}
	w.list[0].readTree()
	awaitRepoPoll(t, &w.repoPolls, root)
	monitor.err = errors.New("notification handle failed")
	expireRepoPoll(&w.repoPolls, root, 3*time.Second)
	w.repoPolls.request(root, treeBusy, w.notifier)
	awaitRepoPoll(t, &w.repoPolls, root)
	if reads.Load() != 2 || monitor.closed != 1 {
		t.Fatal("failed notification did not restore busy polling and close its handle")
	}
	expireRepoPoll(&w.repoPolls, root, 3*time.Second)
	w.repoPolls.request(root, treeBusy, w.notifier)
	awaitRepoPoll(t, &w.repoPolls, root)
	if reads.Load() != 3 {
		t.Fatal("unsupported monitor prevented regular polling")
	}
	w.repoPolls.prune(nil)
	if monitor.closed != 1 || w.repoPolls.snapshot(root) != nil {
		t.Fatal("pruning retained a failed monitor or closed it twice")
	}
}

func TestRepoPollNotificationDuringReadSurvivesCompletion(t *testing.T) {
	root := pollRoot(t)
	w := pollSessions(t, root)
	monitor := &testRepoChangeMonitor{}
	w.repoPolls.watch = func(string) (repoChangeMonitor, error) { return monitor, nil }
	var reads atomic.Int32
	release := make(chan struct{})
	w.repoPolls.read = func(_ context.Context, dir string) repo.Status {
		reads.Add(1)
		<-release
		return repo.Status{Git: true, Root: dir}
	}
	w.repoPolls.request(root, treeBusy, w.notifier)
	waitFor(t, "initial blocked poll", func() bool { return reads.Load() == 1 })
	monitor.dirty = true
	w.repoPolls.request(root, treeBusy, w.notifier)
	close(release)
	awaitRepoPoll(t, &w.repoPolls, root)
	expireRepoPoll(&w.repoPolls, root, 3*time.Second)
	w.repoPolls.request(root, treeBusy, w.notifier)
	awaitRepoPoll(t, &w.repoPolls, root)
	if reads.Load() != 2 {
		t.Fatal("completing a poll discarded a notification received during it")
	}
}

func TestRepoPollMonitorBelongsToWorktreeUntilLastPeerLeaves(t *testing.T) {
	root := pollRoot(t)
	w := pollSessions(t, root, root)
	monitor := &testRepoChangeMonitor{}
	watchCalls := 0
	w.repoPolls.watch = func(string) (repoChangeMonitor, error) {
		watchCalls++
		return monitor, nil
	}
	w.repoPolls.read = func(_ context.Context, dir string) repo.Status { return repo.Status{Git: true, Root: dir} }
	for _, session := range w.list {
		session.readTree()
	}
	awaitRepoPoll(t, &w.repoPolls, root)
	if watchCalls != 1 {
		t.Fatal("sessions duplicated a worktree's notification handles")
	}
	for i, session := range w.list {
		if err := session.SetDirectory(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if want := i; monitor.closed != want {
			t.Fatalf("after peer %d moved: monitor closed %d times, want %d", i, monitor.closed, want)
		}
	}
}

func TestRepoWatchDirectoriesResolveExternalGitAndCommonDirectories(t *testing.T) {
	root, metadata := t.TempDir(), t.TempDir()
	gitDir := filepath.Join(metadata, "worktrees", "linked")
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "commondir"), []byte("../..\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	directories, err := repoWatchDirectories(root)
	if err != nil || len(directories) != 2 || !repo.SameRoot(directories[0], root) || !repo.SameRoot(directories[1], metadata) {
		t.Fatalf("watch directories = %v, %v", directories, err)
	}
}
