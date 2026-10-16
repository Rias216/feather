package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCombinedReviewIncludesStagedAndWorkingChanges(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "staged\n")
	fixtureGit(t, root, "add", "tracked.txt")
	writeFixture(t, root, "tracked.txt", "staged\nworking\n")
	result := executeFixture(t, root, Request{Action: "diff", Path: "tracked.txt", Combined: true})
	for _, text := range []string{"-base", "+staged", "+working"} {
		if !strings.Contains(result.Diff, text) {
			t.Fatalf("combined review omitted %q: %s", text, result.Diff)
		}
	}
	if strings.Contains(result.Diff, "-staged") {
		t.Fatalf("review only showed working changes: %s", result.Diff)
	}
	if got := fixtureGit(t, root, "show", ":tracked.txt"); got != "staged" {
		t.Fatalf("review changed the index: %q", got)
	}
	writeFixture(t, root, "new.txt", "untracked\n")
	if got := executeFixture(t, root, Request{Action: "diff", Path: "new.txt", Combined: true}).Diff; !strings.Contains(got, "+untracked") {
		t.Fatalf("new file = %s", got)
	}
}

func TestCombinedReviewBeforeInitialCommit(t *testing.T) {
	root := fixture(t, false)
	writeFixture(t, root, "new.txt", "index\n")
	fixtureGit(t, root, "add", "new.txt")
	writeFixture(t, root, "new.txt", "working\n")
	result := executeFixture(t, root, Request{Action: "diff", Path: "new.txt", Combined: true})
	if !strings.Contains(result.Diff, "+working") || strings.Contains(result.Diff, "+index") {
		t.Fatalf("unborn combined diff = %s", result.Diff)
	}
	if err := os.Remove(filepath.Join(root, "new.txt")); err != nil {
		t.Fatal(err)
	}
	if result := executeFixture(t, root, Request{Action: "diff", Path: "new.txt", Combined: true}); result.Diff != "" {
		t.Fatalf("net deleted new file = %s", result.Diff)
	}
}

func TestHistoryReadsCommitsWithoutChangingTheWorktree(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "second\n")
	fixtureGit(t, root, "add", "tracked.txt")
	fixtureGit(t, root, "commit", "--quiet", "-m", "second <literal> commit")
	writeFixture(t, root, "tracked.txt", "unsaved work\n")
	history := executeFixture(t, root, Request{Action: "history"})
	if len(history.Commits) != 2 || history.Commits[0].Subject != "second <literal> commit" {
		t.Fatalf("history = %+v", history.Commits)
	}
	detail := executeFixture(t, root, Request{Action: "commit-show", Text: history.Commits[0].Hash})
	if !strings.Contains(detail.Diff, "+second") {
		t.Fatalf("commit = %s", detail.Diff)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "tracked.txt")); string(data) != "unsaved work\n" {
		t.Fatalf("history changed worktree: %s", data)
	}
	for _, value := range []string{"--all", "HEAD", strings.Repeat("g", 40)} {
		if _, err := Execute(context.Background(), root, Request{Action: "commit-show", Text: value}); err == nil {
			t.Fatalf("accepted invalid commit %q", value)
		}
	}
	unborn := executeFixture(t, fixture(t, false), Request{Action: "history"})
	if unborn.Commits == nil || len(unborn.Commits) != 0 {
		t.Fatalf("unborn history = %+v", unborn)
	}
}

func TestStashPreservesBothVersionsAndUntrackedFiles(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "staged\n")
	fixtureGit(t, root, "add", "tracked.txt")
	writeFixture(t, root, "tracked.txt", "working\n")
	writeFixture(t, root, "new.txt", "new work\n")
	saved := executeFixture(t, root, Request{Action: "stash-save", Text: "work --literal $(text)"})
	if saved.Status == nil || !saved.Status.Clean() {
		t.Fatalf("stash did not clean worktree: %+v", saved.Status)
	}
	stashes := executeFixture(t, root, Request{Action: "stashes"}).Stashes
	if len(stashes) != 1 || !strings.Contains(stashes[0].Message, "work --literal $(text)") {
		t.Fatalf("stashes = %+v", stashes)
	}
	preview := executeFixture(t, root, Request{Action: "stash-show", Text: stashes[0].Hash})
	if !strings.Contains(preview.Diff, "+working") || !strings.Contains(preview.Diff, "+new work") {
		t.Fatalf("stash preview omitted changes: %s", preview.Diff)
	}
	writeFixture(t, root, "dirty.txt", "keep me\n")
	if _, err := Execute(context.Background(), root, Request{Action: "stash-apply", Text: stashes[0].Hash}); err == nil {
		t.Fatal("applied a stash over a dirty worktree")
	}
	if err := os.Remove(filepath.Join(root, "dirty.txt")); err != nil {
		t.Fatal(err)
	}
	executeFixture(t, root, Request{Action: "stash-apply", Text: stashes[0].Hash})
	if got := fixtureGit(t, root, "show", ":tracked.txt"); got != "staged" {
		t.Fatalf("stash lost staged content: %q", got)
	}
	for name, want := range map[string]string{"tracked.txt": "working\n", "new.txt": "new work\n"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(data) != want {
			t.Fatalf("stash lost %s: %q, %v", name, data, err)
		}
	}
	if retained := executeFixture(t, root, Request{Action: "stashes"}).Stashes; len(retained) != 1 || retained[0].Hash != stashes[0].Hash {
		t.Fatalf("apply deleted saved copy: %+v", retained)
	}
}

func TestPublishConfiguresUpstreamWithoutForce(t *testing.T) {
	root := fixture(t, true)
	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "--quiet")
	fixtureGit(t, root, "remote", "add", "origin", remote)
	remotes := executeFixture(t, root, Request{Action: "remotes"}).Remotes
	if len(remotes) != 1 || remotes[0] != "origin" {
		t.Fatalf("remotes = %+v", remotes)
	}
	before := Read(root)
	request := Request{Action: "publish", Remote: "origin", ExpectedBranch: before.Branch, ExpectedHead: before.Head}
	result := executeFixture(t, root, request)
	if result.Status == nil || result.Status.Upstream != "origin/main" {
		t.Fatalf("upstream = %+v", result.Status)
	}
	if got := fixtureGit(t, remote, "rev-parse", "refs/heads/main"); got != before.Head {
		t.Fatalf("published wrong commit: %s", got)
	}
	if _, err := Execute(context.Background(), root, request); err == nil {
		t.Fatal("stale publish accepted after upstream changed")
	}
	fixtureGit(t, root, "branch", "--unset-upstream")
	fixtureGit(t, root, "checkout", "--detach", "--quiet")
	if _, err := Execute(context.Background(), root, Request{Action: "publish", Remote: "origin"}); err == nil {
		t.Fatal("published detached HEAD")
	}
}
