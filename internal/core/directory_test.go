package core

import (
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/repo"
	uv "github.com/charmbracelet/ultraviolet"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDirectoryValidation(t *testing.T) {
	base := t.TempDir()
	sub := filepath.Join(base, "folder with spaces")
	os.Mkdir(sub, 0o700)
	file := filepath.Join(base, "file")
	os.WriteFile(file, []byte("x"), 0o600)
	for _, in := range []string{sub, "folder with spaces"} {
		got, e := ResolveDirectory(base, in)
		if e != nil || got != sub {
			t.Fatal(got, e)
		}
	}
	for _, in := range []string{file, "missing"} {
		if _, e := ResolveDirectory(base, in); e == nil {
			t.Fatal("accepted", in)
		}
	}
}

func TestRepoStatusStaysWithItsDirectory(t *testing.T) {
	s := newSession(t, 160, 30)
	defer s.Shutdown()
	first, second := t.TempDir(), t.TempDir()
	for _, dir := range []string{first, second} {
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	first, _ = repo.Root(first)
	second, _ = repo.Root(second)
	if err := s.SetDirectory(first); err != nil {
		t.Fatal(err)
	}
	s.SetRepoStatus(repo.Status{Git: true, Root: first, Branch: "first"})
	previous := s.tree.Load()
	s.SetRepoStatus(repo.Status{Git: true, Root: first, Branch: "fresh"})
	stale := repo.Status{Git: true, Root: first, Branch: "stale"}
	if s.tree.CompareAndSwap(previous, &stale) {
		t.Fatal("older poll replaced mutation status")
	}
	if status := s.Repo(); status.Branch != "fresh" {
		t.Fatalf("fresh status = %+v", status)
	}
	if err := s.SetDirectory(second); err != nil {
		t.Fatal(err)
	}
	if status := s.Repo(); status.Git {
		t.Fatal("old directory status remained visible")
	}
	s.SetRepoStatus(stale)
	if status := s.Repo(); status.Git {
		t.Fatal("old operation changed the new directory")
	}
	s.SetRepoStatus(repo.Status{Git: true, Root: second, Branch: "second"})
	if status := s.Repo(); status.Root != second || status.Branch != "second" {
		t.Fatalf("new directory status = %+v", status)
	}
}
func TestWorkspaceAndRestartDirectories(t *testing.T) {
	s := newSession(t, 160, 30)
	defer s.Shutdown()
	id := open(t, s, "owner", shellArgv())
	old := s.Pane(id)
	original := old.WorkDir()
	dir := t.TempDir()
	if e := s.SetDirectory(dir); e != nil {
		t.Fatal(e)
	}
	if old.WorkDir() != original {
		t.Fatal("changed existing process")
	}
	next := open(t, s, "next", shellArgv())
	if s.Pane(next).WorkDir() != dir {
		t.Fatal("future launch did not use workspace")
	}
	if e := s.RestartHere(id, dir, false); e == nil || s.Pane(id) != old || !old.Running() {
		t.Fatal("restart without confirmation")
	}
	if e := s.RestartHere(id, filepath.Join(dir, "missing"), true); e == nil || !old.Running() {
		t.Fatal("invalid restart stopped process")
	}
	if e := s.RestartHere(id, dir, true); e != nil {
		t.Fatal(e)
	}
	replacement := s.Pane(id)
	if replacement == old || replacement.Generation == old.Generation || replacement.WorkDir() != dir {
		t.Fatal("restart did not replace generation/directory")
	}
	s.Events = nil
	s.OnExit(ExitInfo{Pane: id, Generation: old.Generation, Code: 9})
	if len(s.Events) != 0 {
		t.Fatal("stale exit changed replacement")
	}
}
func TestDirectoryCancelAndPrecedence(t *testing.T) {
	s := newSession(t, 160, 30)
	defer s.Shutdown()
	id := open(t, s, "owner", shellArgv())
	old := s.Pane(id)
	s.BeginDirectory("restart")
	s.OnKey(uv.KeyPressEvent{Code: uv.KeyEscape})
	if s.DirectoryMode != "" || s.Pane(id) != old || !old.Running() {
		t.Fatal("cancel changed process")
	}
	workspace := t.TempDir()
	sub := filepath.Join(workspace, "configured")
	os.Mkdir(sub, 0o700)
	s.SetDirectory(workspace)
	s.Cfg.Agents = append(s.Cfg.Agents, config.Agent{Name: "custom", Argv: shellArgv(), Dir: "configured"})
	spec, e := s.SpecFor("custom")
	if e != nil {
		t.Fatal(e)
	}
	n, e := s.Open(spec, nil, nil)
	if e != nil || s.Pane(n).WorkDir() != sub {
		t.Fatal("configured dir", e)
	}
	explicit := t.TempDir()
	spec.Dir = explicit
	n, e = s.Open(spec, nil, nil)
	if e != nil || s.Pane(n).WorkDir() != explicit {
		t.Fatal("explicit dir", e)
	}
	if strings.Contains(strings.Join(s.Pane(n).Spec.Argv, " "), "FEATHER_BROWSER_TOKEN") {
		t.Fatal("token in argv")
	}
}
func TestSpawnRejectsBrowserPane(t *testing.T) {
	if _, e := Spawn(SpawnOptions{Spec: Spec{Kind: KindBrowser}}); e == nil {
		t.Fatal("browser tile spawned")
	}
}

func TestWorkspaceCachesBranchUntilRefreshOrDirectoryChange(t *testing.T) {
	s := newSession(t, 120, 40)
	dir := t.TempDir()
	git := filepath.Join(dir, ".git")
	if err := os.Mkdir(git, 0o700); err != nil {
		t.Fatal(err)
	}
	head := filepath.Join(git, "HEAD")
	if err := os.WriteFile(head, []byte("ref: refs/heads/first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDirectory(dir); err != nil {
		t.Fatal(err)
	}
	if got := s.Workspace(); got.Path != dir || got.Branch != "first" {
		t.Fatalf("initial workspace = %+v", got)
	}
	if err := os.WriteFile(head, []byte("ref: refs/heads/second\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.Workspace().Branch; got != "first" {
		t.Fatalf("uncached branch = %q", got)
	}
	s.workspaceAt = time.Now().Add(-2 * time.Second)
	if got := s.Workspace().Branch; got != "second" {
		t.Fatalf("refreshed branch = %q", got)
	}
	next := t.TempDir()
	if err := s.SetDirectory(next); err != nil {
		t.Fatal(err)
	}
	if got := s.Workspace(); got.Path != next || got.Branch != "" {
		t.Fatalf("changed directory = %+v", got)
	}
}
