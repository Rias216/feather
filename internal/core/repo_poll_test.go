package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/repo"
)

func pollSessions(t *testing.T, directories ...string) *Sessions {
	t.Helper()
	w := &Sessions{cfg: config.Defaults(), notifier: NewNotifier()}
	// Most cache tests exercise polling independently of host notifications.
	w.repoPolls.watch = func(string) (repoChangeMonitor, error) { return nil, nil }
	for _, dir := range directories {
		w.list = append(w.list, &Session{sessions: w, Cfg: w.cfg, cwd: dir, Sidebar: true, notifier: w.notifier})
	}
	t.Cleanup(w.repoPolls.close)
	return w
}

func pollRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	root, _ := repo.Root(dir)
	return root
}

func awaitRepoPoll(t *testing.T, c *repoPollCache, root string) {
	t.Helper()
	waitFor(t, "repository poll completion", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		entry := c.entries[repoPollKey(root)]
		return entry != nil && entry.status != nil && !entry.running
	})
}

func expireRepoPoll(c *repoPollCache, root string, age time.Duration) {
	c.mu.Lock()
	c.entries[repoPollKey(root)].at = time.Now().Add(-age)
	c.mu.Unlock()
}

func TestRepoPollSharesWorktreeAndPreservesSessionFiles(t *testing.T) {
	root := pollRoot(t)
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	w := pollSessions(t, root, child, root, child, root, child, root, child)
	var calls atomic.Int32
	release := make(chan struct{})
	w.repoPolls.read = func(ctx context.Context, dir string) repo.Status {
		calls.Add(1)
		<-release
		return repo.Status{Git: true, Root: dir, Branch: "main", Files: []repo.File{{Path: "tracked.txt"}}}
	}
	for _, s := range w.list {
		s.readTree()
	}
	waitFor(t, "one shared read", func() bool { return calls.Load() == 1 })
	close(release)
	awaitRepoPoll(t, &w.repoPolls, root)
	for _, s := range w.list {
		if status := s.Repo(); status.Branch != "main" || len(status.Files) != 1 {
			t.Fatalf("shared snapshot = %+v", status)
		}
		if s.Workspace().Path != s.cwd {
			t.Fatal("shared poll changed the session directory")
		}
	}
	first := w.list[0].Repo()
	first.Files[0].Path = "local-only"
	if got := w.list[1].Repo().Files[0].Path; got != "tracked.txt" {
		t.Fatalf("sessions share mutable file storage: %s", got)
	}
	if got := w.repoPolls.snapshot(root).Files[0].Path; got != "tracked.txt" {
		t.Fatalf("session mutated shared storage: %s", got)
	}
	for _, s := range w.list {
		s.readTree()
	}
	if calls.Load() != 1 {
		t.Fatalf("fresh snapshot read %d times", calls.Load())
	}
	// Quiet sessions keep their fifteen-second cadence. An active session
	// sharing their root can request the normal two-second cadence.
	expireRepoPoll(&w.repoPolls, root, 3*time.Second)
	w.repoPolls.request(root, treeQuiet, w.notifier)
	if calls.Load() != 1 {
		t.Fatal("quiet cadence changed")
	}
	w.repoPolls.request(root, treeBusy, w.notifier)
	waitFor(t, "busy refresh", func() bool { return calls.Load() == 2 })
	awaitRepoPoll(t, &w.repoPolls, root)
	waitFor(t, "shared poll wakeup", func() bool { return len(w.notifier.Wake) != 0 })
}

func TestRepoPollActionSupersedesCancelledPollAndUpdatesPeers(t *testing.T) {
	root := pollRoot(t)
	head := filepath.Join(root, ".git", "HEAD")
	if err := os.WriteFile(head, []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := pollSessions(t, root, root)
	for _, s := range w.list {
		s.Workspace()
		s.Dirty = false
	}
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	w.repoPolls.read = func(ctx context.Context, dir string) repo.Status {
		started <- ctx
		<-release // Deliberately complete with stale data despite cancellation.
		return repo.Status{Git: true, Root: dir, Branch: "stale"}
	}
	w.list[0].readTree()
	var ctx context.Context
	select {
	case ctx = <-started:
	case <-time.After(time.Second):
		t.Fatal("poll did not start")
	}
	if err := os.WriteFile(head, []byte("ref: refs/heads/fresh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh := repo.Status{Git: true, Root: root, Branch: "fresh", Files: []repo.File{{Path: "fresh.txt"}}}
	w.list[0].SetRepoStatus(fresh)
	select {
	case <-ctx.Done():
	default:
		t.Fatal("explicit status did not cancel the older poll")
	}
	fresh.Files[0].Path = "caller-owned"
	for _, s := range w.list {
		if status := s.Repo(); status.Branch != "fresh" || status.Files[0].Path != "fresh.txt" {
			t.Fatalf("action snapshot = %+v", status)
		}
		if !s.Dirty || s.Workspace().Branch != "fresh" {
			t.Fatal("peer did not refresh its display metadata immediately")
		}
	}
	close(release)
	awaitRepoPoll(t, &w.repoPolls, root)
	if status := w.list[1].Repo(); status.Branch != "fresh" {
		t.Fatalf("late cancelled poll replaced action status: %+v", status)
	}
}

func TestRepoPollPrunesUnusedRootsAndCancelsShutdown(t *testing.T) {
	first, second := pollRoot(t), pollRoot(t)
	w := pollSessions(t, first, first)
	started := make(chan context.Context, 2)
	finished := make(chan struct{}, 2)
	w.repoPolls.read = func(ctx context.Context, dir string) repo.Status {
		started <- ctx
		<-ctx.Done()
		finished <- struct{}{}
		return repo.Status{Git: true, Root: dir, Err: ctx.Err().Error()}
	}
	w.list[0].readTree()
	ctx := <-started
	if err := w.list[0].SetDirectory(second); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatal("moving one session cancelled a peer's poll")
	}
	if err := w.list[1].SetDirectory(second); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || w.repoPolls.snapshot(first) != nil {
		t.Fatal("unused worktree retained an active read or snapshot")
	}
	w.list[0].readTree()
	current := <-started
	w.repoPolls.close()
	if current.Err() == nil {
		t.Fatal("shutdown retained an active poll")
	}
	for range 2 {
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Fatal("cancelled worker did not finish")
		}
	}
	w.repoPolls.request(second, 0, w.notifier)
	w.repoPolls.publish(repo.Status{Git: true, Root: second})
	w.repoPolls.mu.Lock()
	defer w.repoPolls.mu.Unlock()
	if len(w.repoPolls.entries) != 0 {
		t.Fatal("closed cache accepted new work")
	}
}

func TestRepoPollActionFollowsWorktreeAfterOwnerMovesOrCloses(t *testing.T) {
	first, second := pollRoot(t), pollRoot(t)
	w := pollSessions(t, first, first, second)
	w.repoPolls.publish(repo.Status{Git: true, Root: first, Branch: "old"})
	w.repoPolls.publish(repo.Status{Git: true, Root: second, Branch: "other"})
	owner, peer := w.list[0], w.list[1]
	if err := owner.SetDirectory(second); err != nil {
		t.Fatal(err)
	}
	owner.SetRepoStatus(repo.Status{Git: true, Root: first, Branch: "moved-owner-result"})
	if got := peer.Repo().Branch; got != "moved-owner-result" {
		t.Fatalf("peer lost action result after owner moved: %s", got)
	}
	if got := owner.Repo().Branch; got != "other" {
		t.Fatalf("action redirected into owner's new worktree: %s", got)
	}
	w.list = w.list[1:]
	w.SetRepoStatus(repo.Status{Git: true, Root: first, Branch: "closed-owner-result"})
	if got := peer.Repo().Branch; got != "closed-owner-result" {
		t.Fatalf("peer lost action result after owner closed: %s", got)
	}
	if err := peer.SetDirectory(second); err != nil {
		t.Fatal(err)
	}
	w.SetRepoStatus(repo.Status{Git: true, Root: first, Branch: "unwatched"})
	if w.repoPolls.snapshot(first) != nil {
		t.Fatal("unwatched action result resurrected an unused cache entry")
	}
}

func TestRepoPollErrorsAndRepositoryTransitionsRecover(t *testing.T) {
	dir := t.TempDir()
	w := pollSessions(t, dir)
	s := w.list[0]
	var calls atomic.Int32
	w.repoPolls.read = func(_ context.Context, root string) repo.Status {
		if calls.Add(1) == 1 {
			return repo.Status{Git: true, Root: root, Err: "read failed"}
		}
		return repo.Status{Git: true, Root: root, Branch: "recovered"}
	}
	s.readTree()
	if calls.Load() != 0 || s.Repo().Git {
		t.Fatal("non-repository directory started Git")
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.workspaceAt = time.Time{}
	s.readTree()
	root, _ := repo.Root(dir)
	awaitRepoPoll(t, &w.repoPolls, root)
	if got := s.Repo().Err; got != "read failed" {
		t.Fatalf("poll failure was hidden: %s", got)
	}
	expireRepoPoll(&w.repoPolls, root, treeQuiet+time.Second)
	s.readTree()
	waitFor(t, "error recovery", func() bool { return s.Repo().Branch == "recovered" })
	if s.Repo().Err != "" {
		t.Fatal("successful refresh retained an error")
	}
	if err := os.Remove(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	s.workspaceAt = time.Time{}
	w.pruneRepoPolls()
	if s.Repo().Git || w.repoPolls.snapshot(root) != nil {
		t.Fatal("removed repository kept displaying its old snapshot")
	}
}

func TestRepoPollRetriesRepositoryBoundaryRacesImmediately(t *testing.T) {
	for _, boundary := range []string{"removed", "different-root"} {
		t.Run(boundary, func(t *testing.T) {
			root := pollRoot(t)
			w := pollSessions(t, root)
			var calls atomic.Int32
			w.repoPolls.read = func(_ context.Context, dir string) repo.Status {
				if calls.Add(1) == 1 {
					if boundary == "removed" {
						return repo.Status{}
					}
					return repo.Status{Git: true, Root: filepath.Dir(dir), Branch: "wrong-root"}
				}
				return repo.Status{Git: true, Root: dir, Branch: "restored"}
			}
			w.list[0].readTree()
			awaitRepoPoll(t, &w.repoPolls, root)
			if w.list[0].Repo().Git {
				t.Fatal("boundary race displayed another repository")
			}
			w.list[0].readTree()
			waitFor(t, "repository boundary recovery", func() bool { return w.list[0].Repo().Branch == "restored" })
			if calls.Load() != 2 {
				t.Fatal("repository boundary race was cached as fresh")
			}
		})
	}
}

func pollGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func TestRepoPollReadOrderingRejectsOlderActionAndPollSnapshots(t *testing.T) {
	root := pollRoot(t)
	w := pollSessions(t, root)
	w.repoPolls.publish(repo.Status{Git: true, Root: root, Branch: "latest", Revision: 20})
	for _, revision := range []uint64{19, 0} {
		w.repoPolls.publish(repo.Status{Git: true, Root: root, Branch: "old-action", Revision: revision})
		if got := w.list[0].Repo().Branch; got != "latest" {
			t.Fatalf("older action revision %d rolled back the cache to %s", revision, got)
		}
	}
	w.repoPolls.read = func(_ context.Context, dir string) repo.Status {
		return repo.Status{Git: true, Root: dir, Branch: "old-poll", Revision: 19}
	}
	w.repoPolls.request(root, 0, w.notifier)
	awaitRepoPoll(t, &w.repoPolls, root)
	if got := w.list[0].Repo().Branch; got != "latest" {
		t.Fatalf("older poll rolled back the cache to %s", got)
	}
}

func TestRepoPollLinkedWorktreesAndFreshActionChecks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	pollGit(t, root, "init", "-q", "--initial-branch=main")
	for key, value := range map[string]string{"user.name": "Feather test", "user.email": "feather@example.invalid", "commit.gpgsign": "false", "core.autocrlf": "false", "core.hooksPath": filepath.Join(root, "no-hooks")} {
		pollGit(t, root, "config", key, value)
	}
	file := filepath.Join(root, "tracked.txt")
	if err := os.WriteFile(file, []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pollGit(t, root, "add", ".")
	pollGit(t, root, "commit", "-qm", "initial")
	linked := filepath.Join(t.TempDir(), "linked")
	pollGit(t, root, "worktree", "add", "-qb", "other", linked)
	root, _ = repo.Root(root)
	linked, _ = repo.Root(linked)
	w := pollSessions(t, root, root, linked)
	for _, s := range w.list {
		s.readTree()
	}
	awaitRepoPoll(t, &w.repoPolls, root)
	awaitRepoPoll(t, &w.repoPolls, linked)
	if w.list[0].Repo().Branch != "main" || w.list[2].Repo().Branch != "other" {
		t.Fatal("linked worktrees shared their branch snapshot")
	}
	before := w.list[0].Repo()
	if err := os.WriteFile(file, []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := repo.Execute(context.Background(), root, repo.Request{Action: "stage", Path: "tracked.txt", ExpectedBranch: before.Branch, ExpectedHead: before.Head})
	if err != nil || result.Status == nil {
		t.Fatalf("stage: %v, %+v", err, result)
	}
	w.list[0].SetRepoStatus(*result.Status)
	if got := w.list[1].Repo(); got.Staged != 1 || got.Untracked != 0 {
		t.Fatalf("peer did not receive mutation status: %+v", got)
	}
	if !w.list[2].Repo().Clean() || w.list[2].Repo().Branch != "other" {
		t.Fatal("mutation affected the other worktree snapshot")
	}
	pollGit(t, root, "checkout", "-qb", "external-change")
	_, err = repo.Execute(context.Background(), root, repo.Request{Action: "unstage", Path: "tracked.txt", ExpectedBranch: before.Branch, ExpectedHead: before.Head})
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("action validation trusted display cache: %v", err)
	}
	if got := w.list[0].Repo().Branch; got != "main" {
		t.Fatalf("fixture did not retain its bounded display cache: %s", got)
	}
	// Switching a session to the linked root must immediately select that
	// worktree's existing snapshot, preserving the original root for its peer.
	if err := w.list[0].SetDirectory(linked); err != nil {
		t.Fatal(err)
	}
	if got := w.list[0].Repo().Branch; got != "other" {
		t.Fatalf("directory switch retained another worktree: %s", got)
	}
	if got := w.list[1].Repo().Branch; got != "main" {
		t.Fatalf("peer directory changed with selection: %s", got)
	}
}
