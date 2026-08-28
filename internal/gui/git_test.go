package gui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/repo"
)

func gitBridge(t *testing.T) (*bridge, string, chan map[string]any) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	root := t.TempDir()
	command := exec.Command("git", "-C", root, "init", "--quiet", "--initial-branch=main")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v, %s", err, output)
	}
	root, _ = repo.Root(root)
	cfg := config.Defaults()
	cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	notifier := core.NewNotifier()
	sessions := core.NewSessions(cfg, notifier)
	b := &bridge{sessions: sessions, notifier: notifier, commands: make(chan func(), 64)}
	t.Cleanup(func() { b.stopGit(); sessions.Shutdown() })
	if err := b.session().SetDirectory(root); err != nil {
		t.Fatal(err)
	}
	events := make(chan map[string]any, 32)
	b.emitEvent = func(name string, data any) {
		if name == "feather:git" {
			events <- data.(map[string]any)
		}
	}
	return b, root, events
}

func gitInput(b *bridge, root, id, action string) inbound {
	status := b.session().Repo()
	return inbound{
		T: "git", Root: root, Session: b.gitSessionID(b.session()), RequestID: id, Action: action,
		ExpectedBranch: status.Branch, ExpectedUpstream: status.Upstream, ExpectedHead: status.Head,
	}
}

func gitCommand(t *testing.T, b *bridge) {
	t.Helper()
	select {
	case command := <-b.commands:
		command()
	case <-time.After(5 * time.Second):
		t.Fatal("git command did not arrive")
	}
}

func gitEvent(t *testing.T, b *bridge, events <-chan map[string]any) map[string]any {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case event := <-events:
			return event
		case command := <-b.commands:
			command()
		case <-timeout:
			t.Fatal("git response did not arrive")
		}
	}
}

func TestGitJobsSerializeWithoutBlockingSessionCommands(t *testing.T) {
	b, root, events := gitBridge(t)
	started := make(chan string, 2)
	release := make(chan struct{}, 2)
	b.gitExecute = func(ctx context.Context, _ string, request repo.Request) (repo.Result, error) {
		started <- request.Action
		select {
		case <-ctx.Done():
			return repo.Result{}, ctx.Err()
		case <-release:
			return repo.Result{}, nil
		}
	}
	b.apply(gitInput(b, root, "first", "diff"))
	gitCommand(t, b)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("git worker did not start")
	}
	b.apply(gitInput(b, root, "second", "branches"))
	b.apply(inbound{T: "session", Do: "rename", Index: 0, Text: "responsive"})
	if b.session().Name != "responsive" {
		t.Fatal("session command was blocked")
	}
	select {
	case action := <-started:
		t.Fatalf("concurrent git command: %s", action)
	default:
	}
	release <- struct{}{}
	first := gitEvent(t, b, events)
	if first["requestId"] != "first" || first["ok"] != true {
		t.Fatalf("first response = %+v", first)
	}
	for {
		select {
		case action := <-started:
			if action != "branches" {
				t.Fatalf("second action = %s", action)
			}
			release <- struct{}{}
			second := gitEvent(t, b, events)
			if second["requestId"] != "second" || second["root"] != root || second["ok"] != true {
				t.Fatalf("second response = %+v", second)
			}
			return
		case command := <-b.commands:
			command()
		case <-time.After(5 * time.Second):
			t.Fatal("second git command did not start")
		}
	}
}

func TestGitQueuedRequestsRejectChangedScope(t *testing.T) {
	b, root, events := gitBridge(t)
	calls := 0
	b.gitExecute = func(context.Context, string, repo.Request) (repo.Result, error) {
		calls++
		return repo.Result{}, nil
	}
	message := gitInput(b, root, "queued", "branches")
	b.apply(message)
	if err := b.session().SetDirectory(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	event := gitEvent(t, b, events)
	if event["requestId"] != "queued" || event["ok"] != false || calls != 0 {
		t.Fatalf("stale scope response = %+v, executions = %d", event, calls)
	}
	if err := b.session().SetDirectory(root); err != nil {
		t.Fatal(err)
	}
	b.sessions.New()
	if err := b.session().SetDirectory(root); err != nil {
		t.Fatal(err)
	}
	b.apply(message)
	event = gitEvent(t, b, events)
	if event["ok"] != false || calls != 0 {
		t.Fatalf("stale session response = %+v, executions = %d", event, calls)
	}
}

func TestGitQueueErrorsStayCorrelated(t *testing.T) {
	b, root, events := gitBridge(t)
	b.gitQueue = make(chan gitJob)
	message := gitInput(b, root, "overflow", "branches")
	b.apply(message)
	event := gitEvent(t, b, events)
	if event["requestId"] != "overflow" || event["session"] != message.Session || event["root"] != root ||
		event["action"] != "branches" || event["ok"] != false || event["error"] != "git queue is full" {
		t.Fatalf("queue error = %+v", event)
	}
	message.RequestID = "missing-snapshot"
	message.Action = "stage"
	b.apply(message)
	event = gitEvent(t, b, events)
	if event["ok"] != false || event["error"] != "refresh the repository before making changes" {
		t.Fatalf("snapshot error = %+v", event)
	}
}

func TestGitMutationPublishesFreshStatus(t *testing.T) {
	b, root, events := gitBridge(t)
	if err := os.WriteFile(filepath.Join(root, "changed.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.session().SetRepoStatus(repo.Read(root))
	message := gitInput(b, root, "stage", "stage")
	message.Path = "changed.txt"
	b.apply(message)
	event := gitEvent(t, b, events)
	if event["ok"] != true {
		t.Fatalf("mutation response = %+v", event)
	}
	status, ok := event["repo"].(repoOut)
	if !ok || status.Staged != 1 || status.Root != root || status.Session != message.Session ||
		len(status.Files) != 1 || !status.Files[0].Staged || status.Files[0].Unstaged {
		t.Fatalf("response status = %+v", status)
	}
	if stored := b.session().Repo(); stored.Staged != 1 || stored.Untracked != 0 {
		t.Fatalf("session status = %+v", stored)
	}
}

func TestGitWorkerFailureIsVisible(t *testing.T) {
	b, root, events := gitBridge(t)
	b.gitExecute = func(context.Context, string, repo.Request) (repo.Result, error) {
		return repo.Result{}, errors.New("remote rejected the update")
	}
	b.apply(gitInput(b, root, "failed", "branches"))
	event := gitEvent(t, b, events)
	if event["requestId"] != "failed" || event["ok"] != false || event["error"] != "remote rejected the update" {
		t.Fatalf("worker failure = %+v", event)
	}
}

func TestRepoSerializationPreservesPartialChangesAndHead(t *testing.T) {
	status := repoState(repo.Status{Git: true, Root: "workspace", Branch: "main", Head: "commit",
		Staged: 1, Changed: 1, Files: []repo.File{{
			Path: "changed.txt", Code: "M", Staged: true, Unstaged: true, IndexCode: "M", WorktreeCode: "M",
		}}})
	if status.Root != "workspace" || status.Head != "commit" || len(status.Files) != 1 ||
		!status.Files[0].Staged || !status.Files[0].Unstaged {
		t.Fatalf("serialized status = %+v", status)
	}
}

func TestHiddenSidebarKeepsWorkspaceAndGitContext(t *testing.T) {
	b, root, _ := gitBridge(t)
	s := b.session()
	s.Sidebar = false
	s.SetRepoStatus(repo.Read(root))
	context := b.sidebar()
	if context.Open || context.Space.Path != root || context.Space.Name != s.Name || context.Space.Branch != "main" {
		t.Fatalf("hidden workspace = %+v", context)
	}
	if !context.Repo.Git || context.Repo.Root != root || context.Repo.Session != b.gitSessionID(s) ||
		context.Repo.Branch != "main" {
		t.Fatalf("hidden repository = %+v", context.Repo)
	}
	if len(context.Items) != 0 || len(context.Events) != 0 || len(context.Openers) != 0 {
		t.Fatal("hidden sidebar populated detailed sections")
	}
}

func TestInitiallyHiddenGUIReadsRepositoryContext(t *testing.T) {
	b, root, _ := gitBridge(t)
	s := b.session()
	s.Sidebar = false
	s.ViewLayout = &core.ViewLayout{}
	if b.sidebar().Repo.Git {
		t.Fatal("fixture already had repository status")
	}
	b.sessions.Tick()
	timeout := time.After(5 * time.Second)
	for {
		context := b.sidebar()
		if context.Repo.Git {
			if context.Open || context.Repo.Root != root || context.Repo.Branch != "main" ||
				context.Repo.Session != b.gitSessionID(s) {
				t.Fatalf("initial hidden repository = %+v", context.Repo)
			}
			return
		}
		select {
		case <-b.notifier.Wake:
		case <-timeout:
			t.Fatal("hidden GUI did not read repository status")
		}
	}
}
