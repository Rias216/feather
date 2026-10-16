package repo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixtureGit(t testing.TB, root string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	cmd.Env = gitEnvironment(false)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, data)
	}
	return strings.TrimSpace(string(data))
}

func fixture(t testing.TB, committed bool) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	fixtureGit(t, root, "init", "--initial-branch=main", "--quiet")
	for key, value := range map[string]string{
		"user.name": "Feather test", "user.email": "feather@example.test", "core.autocrlf": "false",
		"core.hooksPath": filepath.Join(root, "no-hooks"), "commit.gpgsign": "false",
	} {
		fixtureGit(t, root, "config", key, value)
	}
	if committed {
		writeFixture(t, root, "tracked.txt", "base\n")
		fixtureGit(t, root, "add", "--", "tracked.txt")
		fixtureGit(t, root, "commit", "--quiet", "-m", "initial")
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return canonical
}

func writeFixture(t testing.TB, root, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func executeFixture(t *testing.T, root string, request Request) Result {
	t.Helper()
	result, err := Execute(context.Background(), root, request)
	if err != nil {
		t.Fatalf("%s: %v", request.Action, err)
	}
	return result
}

func TestRefreshAndGuardedMutationReturnDecoratedStatus(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "staged\nextra\n")
	fixtureGit(t, root, "add", "tracked.txt")
	writeFixture(t, root, "tracked.txt", "working\nextra\nlast\n")
	writeFixture(t, root, "new.txt", "new\n")
	refreshed := executeFixture(t, root, Request{Action: "refresh"}).Status
	if refreshed == nil || refreshed.Err != "" || len(refreshed.Files) != 2 || refreshed.Staged != 1 || refreshed.Changed != 1 || refreshed.Untracked != 1 {
		t.Fatalf("refresh = %+v", refreshed)
	}
	for _, file := range refreshed.Files {
		if file.Touched.IsZero() || !file.WorkingStats.Known || file.Staged && !file.StagedStats.Known {
			t.Fatalf("refresh omitted displayed metadata: %+v", file)
		}
	}
	result := executeFixture(t, root, Request{Action: "stage", Path: "tracked.txt",
		ExpectedBranch: refreshed.Branch, ExpectedHead: refreshed.Head, ExpectedUpstream: refreshed.Upstream})
	if result.Status == nil || result.Status.Revision <= refreshed.Revision || len(result.Status.Files) != 2 || result.Status.Staged != 1 || result.Status.Changed != 0 || result.Status.Untracked != 1 {
		t.Fatalf("action status = %+v", result.Status)
	}
	for _, file := range result.Status.Files {
		if file.Path == "tracked.txt" && file.StagedStats != (LineStats{Added: 3, Removed: 1, Known: true}) {
			t.Fatalf("action omitted fresh staged counts: %+v", file)
		}
		if file.Path == "new.txt" && file.WorkingStats != (LineStats{Added: 1, Known: true}) {
			t.Fatalf("action omitted untracked counts: %+v", file)
		}
	}
}

func TestOperationsKeepPartialStagingSeparate(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "staged\n")
	executeFixture(t, root, Request{Action: "stage", Path: "tracked.txt"})
	writeFixture(t, root, "tracked.txt", "worktree\n")
	writeFixture(t, root, "untracked.txt", "other\n")
	status := Read(root)
	if status.Staged != 1 || status.Changed != 1 || status.Untracked != 1 || status.Total() != 2 {
		t.Fatalf("partial status = %+v", status)
	}
	for _, file := range status.Files {
		if file.Path == "tracked.txt" && (!file.Staged || !file.Unstaged || file.IndexCode != "M" || file.WorktreeCode != "M") {
			t.Fatalf("partial file = %+v", file)
		}
	}
	staged := executeFixture(t, root, Request{Action: "diff", Path: "tracked.txt", Staged: true})
	unstaged := executeFixture(t, root, Request{Action: "diff", Path: "tracked.txt"})
	if !strings.Contains(staged.Diff, "+staged") || strings.Contains(staged.Diff, "+worktree") ||
		!strings.Contains(unstaged.Diff, "+worktree") || !strings.Contains(unstaged.Diff, "-staged") {
		t.Fatalf("staged = %s\nunstaged = %s", staged.Diff, unstaged.Diff)
	}
	message := "subject $(literal); --not-an-option\n\nbody"
	result := executeFixture(t, root, Request{Action: "commit", Text: message})
	if result.Status == nil || result.Status.Staged != 0 || result.Status.Changed != 1 {
		t.Fatalf("commit status = %+v", result.Status)
	}
	if got := fixtureGit(t, root, "show", "HEAD:tracked.txt"); got != "staged" {
		t.Fatalf("committed content = %q", got)
	}
	if got := fixtureGit(t, root, "log", "-1", "--format=%B"); got != message {
		t.Fatalf("commit message = %q", got)
	}
	if data, err := os.ReadFile(filepath.Join(root, "tracked.txt")); err != nil || string(data) != "worktree\n" {
		t.Fatalf("worktree = %q, %v", data, err)
	}
	if _, err := Execute(context.Background(), root, Request{Action: "commit", Text: "nothing staged"}); err == nil {
		t.Fatal("empty index committed")
	}
}

func TestOperationsStageLiteralPathsAndUnstageWithoutDeleting(t *testing.T) {
	root := fixture(t, true)
	for _, path := range []string{"literal[1].txt", "literal1.txt", "--all", "folder/spaced Ω.txt"} {
		writeFixture(t, root, path, "new\n")
	}
	executeFixture(t, root, Request{Action: "stage", Path: "literal[1].txt"})
	if got := fixtureGit(t, root, "diff", "--cached", "--name-only"); got != "literal[1].txt" {
		t.Fatalf("literal stage matched %q", got)
	}
	executeFixture(t, root, Request{Action: "stage", Path: "--all"})
	executeFixture(t, root, Request{Action: "unstage", Path: "literal[1].txt"})
	if got := fixtureGit(t, root, "diff", "--cached", "--name-only"); got != "--all" {
		t.Fatalf("literal unstage left %q", got)
	}
	executeFixture(t, root, Request{Action: "stage"})
	executeFixture(t, root, Request{Action: "unstage"})
	if got := fixtureGit(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("unstage all left %q", got)
	}
	if status := Read(root); status.Untracked != 4 {
		t.Fatalf("unstaging lost files: %+v", status)
	}
}

func TestOperationsUnstageUnbornAndRenamedFiles(t *testing.T) {
	t.Run("unborn", func(t *testing.T) {
		root := fixture(t, false)
		writeFixture(t, root, "new.txt", "index\n")
		executeFixture(t, root, Request{Action: "stage", Path: "new.txt"})
		writeFixture(t, root, "new.txt", "worktree\n")
		executeFixture(t, root, Request{Action: "unstage", Path: "new.txt"})
		if status := Read(root); status.Staged != 0 || status.Untracked != 1 {
			t.Fatalf("unborn status = %+v", status)
		}
		executeFixture(t, root, Request{Action: "stage"})
		executeFixture(t, root, Request{Action: "unstage"})
		if data, err := os.ReadFile(filepath.Join(root, "new.txt")); err != nil || string(data) != "worktree\n" {
			t.Fatalf("unborn worktree = %q, %v", data, err)
		}
	})
	t.Run("rename", func(t *testing.T) {
		root := fixture(t, true)
		if err := os.Rename(filepath.Join(root, "tracked.txt"), filepath.Join(root, "renamed.txt")); err != nil {
			t.Fatal(err)
		}
		executeFixture(t, root, Request{Action: "stage"})
		status := Read(root)
		if len(status.Files) != 1 || status.Files[0].OriginalPath != "tracked.txt" {
			t.Fatalf("rename status = %+v", status)
		}
		diff := executeFixture(t, root, Request{Action: "diff", Path: "renamed.txt", Staged: true})
		if !strings.Contains(diff.Diff, "a/tracked.txt") || !strings.Contains(diff.Diff, "b/renamed.txt") {
			t.Fatalf("rename diff = %s", diff.Diff)
		}
		executeFixture(t, root, Request{Action: "unstage", Path: "renamed.txt"})
		if got := fixtureGit(t, root, "diff", "--cached", "--name-only"); got != "" {
			t.Fatalf("rename remained staged: %q", got)
		}
		if _, err := os.Stat(filepath.Join(root, "renamed.txt")); err != nil {
			t.Fatal("unstaging removed renamed file")
		}
	})
}

func TestOperationsPreviewUntrackedAndSuppressDiffCommands(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "changed\n")
	writeFixture(t, root, ".gitattributes", "tracked.txt diff=unsafe\n")
	fixtureGit(t, root, "config", "diff.external", "feather-missing-external-diff")
	fixtureGit(t, root, "config", "diff.unsafe.textconv", "feather-missing-textconv")
	diff := executeFixture(t, root, Request{Action: "diff", Path: "tracked.txt"})
	if !strings.Contains(diff.Diff, "+changed") {
		t.Fatalf("tracked diff = %q", diff.Diff)
	}
	writeFixture(t, root, "untracked.txt", "first\nsecond")
	diff = executeFixture(t, root, Request{Action: "diff", Path: "untracked.txt"})
	if !strings.Contains(diff.Diff, "+first\n+second") || !strings.Contains(diff.Diff, "No newline at end of file") {
		t.Fatalf("untracked diff = %q", diff.Diff)
	}
	writeFixture(t, root, "binary.bin", "\x00secret")
	diff = executeFixture(t, root, Request{Action: "diff", Path: "binary.bin"})
	if !strings.Contains(diff.Diff, "Binary files") || strings.Contains(diff.Diff, "secret") {
		t.Fatalf("binary diff = %q", diff.Diff)
	}
	writeFixture(t, root, "large.txt", strings.Repeat("line\n", outputLimit))
	diff = executeFixture(t, root, Request{Action: "diff", Path: "large.txt"})
	if !diff.Truncated || len(diff.Diff) > outputLimit+4096 {
		t.Fatalf("large diff length = %d, truncated = %v", len(diff.Diff), diff.Truncated)
	}
}

func TestOperationsRejectPathsOutsideRepositoryAndGitMetadata(t *testing.T) {
	root := fixture(t, true)
	for _, path := range []string{"../outside", "folder/../../outside", ".git/config", "folder/.git/config", "/outside", "C:\\outside", ".", "folder//file", "file\x00tail"} {
		if _, err := Execute(context.Background(), root, Request{Action: "stage", Path: path}); err == nil {
			t.Errorf("accepted path %q", path)
		}
	}
	subdir := filepath.Join(root, "subdir")
	if err := os.Mkdir(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Execute(context.Background(), subdir, Request{Action: "stage"}); err == nil {
		t.Fatal("accepted non-root directory")
	}
	outside := t.TempDir()
	writeFixture(t, outside, "secret.txt", "outside secret")
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err == nil {
		if _, err := Execute(context.Background(), root, Request{Action: "diff", Path: "linked/secret.txt"}); err == nil {
			t.Fatal("followed directory symlink outside repository")
		}
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err == nil {
		diff := executeFixture(t, root, Request{Action: "diff", Path: "link.txt"})
		if strings.Contains(diff.Diff, "outside secret") {
			t.Fatal("preview followed a file symlink")
		}
	}
}

func TestOperationsIgnoreInheritedGitScopeAndRespectCancellation(t *testing.T) {
	root := fixture(t, true)
	other := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "first\n")
	writeFixture(t, other, "tracked.txt", "second\n")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	executeFixture(t, root, Request{Action: "stage"})
	if status := Read(other); status.Staged != 0 || status.Changed != 1 {
		t.Fatalf("other repository changed: %+v", status)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Execute(ctx, root, Request{Action: "unstage"}); err == nil {
		t.Fatal("cancelled operation ran")
	}
	if status := Read(root); status.Staged != 1 {
		t.Fatal("cancelled operation changed the index")
	}
}

func TestOperationsSwitchBranchesWithoutOverwritingChanges(t *testing.T) {
	root := fixture(t, true)
	executeFixture(t, root, Request{Action: "checkout", Text: "feature/new", Create: true})
	writeFixture(t, root, "tracked.txt", "feature\n")
	executeFixture(t, root, Request{Action: "stage"})
	executeFixture(t, root, Request{Action: "commit", Text: "feature"})
	executeFixture(t, root, Request{Action: "checkout", Text: "main"})
	branches := executeFixture(t, root, Request{Action: "branches"}).Branches
	if len(branches) != 2 || branches[0].Name != "feature/new" || branches[1].Name != "main" || !branches[1].Current {
		t.Fatalf("branches = %+v", branches)
	}
	writeFixture(t, root, "tracked.txt", "keep my edits\n")
	if _, err := Execute(context.Background(), root, Request{Action: "checkout", Text: "feature/new"}); err == nil {
		t.Fatal("switch overwrote edits")
	}
	for _, name := range []string{"--detach", "../escape", "@{-1}", "HEAD", "bad name"} {
		if _, err := Execute(context.Background(), root, Request{Action: "checkout", Text: name, Create: true}); err == nil {
			t.Errorf("accepted branch %q", name)
		}
	}
	if data, err := os.ReadFile(filepath.Join(root, "tracked.txt")); err != nil || string(data) != "keep my edits\n" {
		t.Fatalf("edits = %q, %v", data, err)
	}
}

func TestOperationsNetworkUsesFastForwardAndNeverForcesPush(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping multi-clone git network flow in -short mode (~5s, ~20 git spawns)")
	}
	root := fixture(t, true)
	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "--initial-branch=main", "--quiet")
	fixtureGit(t, root, "remote", "add", "origin", remote)
	fixtureGit(t, root, "push", "--quiet", "--set-upstream", "origin", "main")
	other := fixture(t, false)
	fixtureGit(t, other, "remote", "add", "origin", remote)
	fixtureGit(t, other, "fetch", "--quiet", "origin")
	fixtureGit(t, other, "switch", "--quiet", "--track", "origin/main")
	writeFixture(t, other, "remote.txt", "remote change\n")
	fixtureGit(t, other, "add", ".")
	fixtureGit(t, other, "commit", "--quiet", "-m", "remote change")
	fixtureGit(t, other, "push", "--quiet")
	executeFixture(t, root, Request{Action: "fetch"})
	if status := Read(root); status.Behind != 1 {
		t.Fatalf("fetch status = %+v", status)
	}
	writeFixture(t, root, "dirty.txt", "keep\n")
	if _, err := Execute(context.Background(), root, Request{Action: "pull"}); err == nil {
		t.Fatal("dirty pull accepted")
	}
	if err := os.Remove(filepath.Join(root, "dirty.txt")); err != nil {
		t.Fatal(err)
	}
	executeFixture(t, root, Request{Action: "pull"})
	if got := fixtureGit(t, root, "rev-parse", "HEAD"); got != fixtureGit(t, other, "rev-parse", "HEAD") {
		t.Fatal("pull did not fast-forward")
	}
	writeFixture(t, root, "local.txt", "local\n")
	executeFixture(t, root, Request{Action: "stage"})
	executeFixture(t, root, Request{Action: "commit", Text: "local"})
	executeFixture(t, root, Request{Action: "push"})
	if got := fixtureGit(t, remote, "rev-parse", "refs/heads/main"); got != fixtureGit(t, root, "rev-parse", "HEAD") {
		t.Fatal("push did not update upstream")
	}
	writeFixture(t, other, "diverged.txt", "remote divergence\n")
	fixtureGit(t, other, "add", ".")
	fixtureGit(t, other, "commit", "--quiet", "-m", "divergent")
	before := fixtureGit(t, remote, "rev-parse", "refs/heads/main")
	fixtureGit(t, other, "config", "remote.origin.push", "+refs/heads/main:refs/heads/main")
	fixtureGit(t, other, "config", "remote.origin.mirror", "true")
	if _, err := Execute(context.Background(), other, Request{Action: "push"}); err == nil {
		t.Fatal("non-fast-forward push accepted")
	}
	if got := fixtureGit(t, remote, "rev-parse", "refs/heads/main"); got != before {
		t.Fatal("rejected push changed upstream")
	}
	localBefore := fixtureGit(t, other, "rev-parse", "HEAD")
	if _, err := Execute(context.Background(), other, Request{Action: "pull"}); err == nil {
		t.Fatal("diverged pull accepted")
	}
	if got := fixtureGit(t, other, "rev-parse", "HEAD"); got != localBefore {
		t.Fatal("rejected pull changed local branch")
	}
}

func TestLimitedBufferDrainsExcessOutput(t *testing.T) {
	buffer := &limitedBuffer{limit: 4}
	if n, err := buffer.Write([]byte("abcdef")); n != 6 || err != nil || buffer.String() != "abcd" || !buffer.truncated {
		t.Fatalf("write = %d, %v, %q, %v", n, err, buffer.String(), buffer.truncated)
	}
	if n, err := buffer.Write([]byte("more")); n != 4 || err != nil || buffer.String() != "abcd" {
		t.Fatalf("drain = %d, %v, %q", n, err, buffer.String())
	}
}

func TestOperationsHandleRenamesAndAllPathsBeyondDisplayLimit(t *testing.T) {
	root := fixture(t, true)
	fixtureGit(t, root, "mv", "tracked.txt", "renamed.txt")
	old := time.Unix(1, 0)
	if err := os.Chtimes(filepath.Join(root, "renamed.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	for i := range fileLimit + 1 {
		writeFixture(t, root, fmt.Sprintf("new-%d.txt", i), "new\n")
	}
	status := Read(root)
	for _, file := range status.Files {
		if file.Path == "renamed.txt" {
			t.Fatal("rename unexpectedly visible")
		}
	}
	executeFixture(t, root, Request{Action: "unstage", Path: "renamed.txt"})
	if got := fixtureGit(t, root, "diff", "--cached", "--name-status"); got != "" {
		t.Fatalf("targeted unstage left staged changes: %q", got)
	}
	executeFixture(t, root, Request{Action: "stage"})
	if status = Read(root); status.Staged != fileLimit+2 || len(status.Files) != fileLimit {
		t.Fatalf("stage all omitted hidden paths: %+v", status)
	}
	executeFixture(t, root, Request{Action: "unstage"})
	if got := fixtureGit(t, root, "diff", "--cached", "--name-status"); got != "" {
		t.Fatalf("unstage all omitted hidden paths: %q", got)
	}
}

func TestOperationsFailedCheckoutReturnsActualStatus(t *testing.T) {
	root := fixture(t, true)
	fixtureGit(t, root, "branch", "topic")
	writeFixture(t, root, "no-hooks/post-checkout", "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(root, "no-hooks", "post-checkout"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := Read(root)
	result, err := Execute(context.Background(), root, Request{Action: "checkout", Text: "topic",
		ExpectedBranch: before.Branch, ExpectedUpstream: before.Upstream, ExpectedHead: before.Head})
	if err == nil {
		t.Fatal("expected failing post-checkout hook")
	}
	if actual := fixtureGit(t, root, "branch", "--show-current"); actual != "topic" {
		t.Fatalf("checkout failed before hook: %q", actual)
	}
	if result.Status == nil || result.Status.Branch != "topic" {
		t.Fatalf("error omitted changed status: %+v, %v", result.Status, err)
	}
}

func TestOperationsRejectStaleBranchAndCommitSnapshots(t *testing.T) {
	root := fixture(t, true)
	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "--initial-branch=main", "--quiet")
	fixtureGit(t, root, "remote", "add", "origin", remote)
	fixtureGit(t, root, "push", "--quiet", "--set-upstream", "origin", "main")
	before := Read(root)
	fixtureGit(t, root, "switch", "--quiet", "-c", "topic")
	fixtureGit(t, root, "branch", "--set-upstream-to", "origin/main")
	writeFixture(t, root, "topic.txt", "topic\n")
	fixtureGit(t, root, "add", ".")
	fixtureGit(t, root, "commit", "--quiet", "-m", "topic")
	result, err := Execute(context.Background(), root, Request{Action: "push",
		ExpectedBranch: before.Branch, ExpectedUpstream: before.Upstream, ExpectedHead: before.Head})
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale branch push: %v", err)
	}
	if actual := fixtureGit(t, remote, "rev-parse", "refs/heads/main"); actual != before.Head {
		t.Fatal("stale branch push changed remote")
	}
	if result.Status == nil || result.Status.Branch != "topic" {
		t.Fatal("stale request omitted fresh status")
	}
	before = Read(root)
	fixtureGit(t, root, "commit", "--quiet", "--allow-empty", "-m", "new head")
	writeFixture(t, root, "unstaged.txt", "do not stage\n")
	_, err = Execute(context.Background(), root, Request{Action: "stage",
		ExpectedBranch: before.Branch, ExpectedUpstream: before.Upstream, ExpectedHead: before.Head})
	if err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale commit stage: %v", err)
	}
	if got := fixtureGit(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("stale stage changed index: %q", got)
	}
}

func TestPushKeepsCapturedCommitWhenHookSwitchesBranches(t *testing.T) {
	root := fixture(t, true)
	remote := t.TempDir()
	fixtureGit(t, remote, "init", "--bare", "--initial-branch=main", "--quiet")
	fixtureGit(t, root, "remote", "add", "origin", remote)
	fixtureGit(t, root, "push", "--quiet", "--set-upstream", "origin", "main")
	fixtureGit(t, root, "switch", "--quiet", "--create", "topic")
	writeFixture(t, root, "topic.txt", "topic\n")
	fixtureGit(t, root, "add", "topic.txt")
	fixtureGit(t, root, "commit", "--quiet", "-m", "topic")
	fixtureGit(t, root, "switch", "--quiet", "main")
	writeFixture(t, root, "main.txt", "main\n")
	fixtureGit(t, root, "add", "main.txt")
	fixtureGit(t, root, "commit", "--quiet", "-m", "main")
	writeFixture(t, root, "no-hooks/pre-push", "#!/bin/sh\ngit switch --quiet topic\n")
	if err := os.Chmod(filepath.Join(root, "no-hooks", "pre-push"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := Read(root)
	result := executeFixture(t, root, Request{Action: "push", ExpectedBranch: before.Branch,
		ExpectedUpstream: before.Upstream, ExpectedHead: before.Head})
	if result.Status == nil || result.Status.Branch != "topic" {
		t.Fatal("hook did not switch branches")
	}
	if actual := fixtureGit(t, remote, "rev-parse", "refs/heads/main"); actual != before.Head {
		t.Fatal("push followed mutable HEAD instead of captured commit")
	}
}

func TestGitDeadlineStopsHooks(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "changed\n")
	fixtureGit(t, root, "add", "tracked.txt")
	writeFixture(t, root, "no-hooks/pre-commit", "#!/bin/sh\nwhile :; do :; done\n")
	if err := os.Chmod(filepath.Join(root, "no-hooks", "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := runGit(ctx, root, nil, false, 4096, "commit", "--quiet", "-m", "timeout")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout error = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("hook outlived deadline by %v", elapsed)
	}
	if got := fixtureGit(t, root, "rev-list", "--count", "HEAD"); got != "1" {
		t.Fatalf("timed-out commit changed HEAD: %s", got)
	}
}
