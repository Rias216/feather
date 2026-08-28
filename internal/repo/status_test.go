package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rec joins porcelain records the way -z does, so the tests read like the
// documentation rather than like an escape sequence.
func rec(records ...string) []byte { return []byte(strings.Join(records, "\x00") + "\x00") }

func TestParseReadsTheBranchLineAndEveryKindOfChange(t *testing.T) {
	var s Status
	Parse(&s, rec(
		"# branch.oid 22a85bce8064280d768537d0eec4506221605cfd",
		"# branch.head feature/panel",
		"# branch.upstream origin/feature/panel",
		"# branch.ab +3 -1",
		"1 .M N... 100644 100644 100644 aaa bbb internal/gui/state.go",
		"1 A. N... 000000 100644 100644 000 ccc internal/repo/status.go",
		"2 R. N... 100644 100644 100644 ddd eee R100 new/name.go",
		"old/name.go",
		"u UU N... 100644 100644 100644 100644 f1 f2 f3 conflicted.go",
		"? .qa/agent.py",
	))

	if s.Branch != "feature/panel" || s.Upstream != "origin/feature/panel" {
		t.Errorf("branch %q upstream %q", s.Branch, s.Upstream)
	}
	if s.Ahead != 3 || s.Behind != 1 {
		t.Errorf("ahead %d behind %d, want 3 and 1", s.Ahead, s.Behind)
	}
	if s.Changed != 1 || s.Staged != 2 || s.Untracked != 1 || s.Conflicts != 1 {
		t.Errorf("changed %d staged %d untracked %d conflicts %d",
			s.Changed, s.Staged, s.Untracked, s.Conflicts)
	}

	want := map[string]string{
		"internal/gui/state.go":   "M",
		"internal/repo/status.go": "A",
		"new/name.go":             "R",
		"conflicted.go":           "U",
		".qa/agent.py":            "?",
	}
	if len(s.Files) != len(want) {
		t.Fatalf("parsed %d files, want %d: %+v", len(s.Files), len(want), s.Files)
	}
	for _, f := range s.Files {
		code, ok := want[f.Path]
		if !ok {
			t.Errorf("unexpected path %q", f.Path)
			continue
		}
		if f.Code != code {
			t.Errorf("%s is %q, want %q", f.Path, f.Code, code)
		}
	}
	// The old name of a rename is a record of its own and must not be counted
	// as a second changed file.
	for _, f := range s.Files {
		if f.Path == "old/name.go" {
			t.Error("the previous name of a rename was parsed as a change")
		}
	}
}

func TestParseKeepsPathsWithSpacesWhole(t *testing.T) {
	var s Status
	Parse(&s, rec(
		"1 .M N... 100644 100644 100644 aaa bbb docs/design notes.md",
		"? some folder/another file.txt",
	))
	if len(s.Files) != 2 {
		t.Fatalf("parsed %d files, want 2", len(s.Files))
	}
	if s.Files[0].Path != "docs/design notes.md" {
		t.Errorf("tracked path is %q", s.Files[0].Path)
	}
	if s.Files[1].Path != "some folder/another file.txt" {
		t.Errorf("untracked path is %q", s.Files[1].Path)
	}
}

func TestParseCombinesStagedDeletionAndUntrackedReplacement(t *testing.T) {
	var status Status
	Parse(&status, rec(
		"1 D. N... 100644 000000 000000 aaa bbb replaced.txt",
		"? replaced.txt",
	))
	if status.Staged != 1 || status.Untracked != 1 || status.Total() != 1 || len(status.Files) != 1 {
		t.Fatalf("replacement status = %+v", status)
	}
	file := status.Files[0]
	if !file.Staged || !file.Unstaged || file.IndexCode != "D" || file.WorktreeCode != "?" {
		t.Fatalf("replacement file = %+v", file)
	}
}

func TestParseNamesADetachedHeadAfterItsCommit(t *testing.T) {
	var s Status
	Parse(&s, rec(
		"# branch.oid 22a85bce8064280d768537d0eec4506221605cfd",
		"# branch.head (detached)",
	))
	if s.Branch != "22a85bc" {
		t.Errorf("detached head reads %q, want the short commit", s.Branch)
	}
}

func TestADirectoryOutsideARepositoryIsNotAnError(t *testing.T) {
	dir := t.TempDir()
	if _, ok := Root(dir); ok {
		t.Fatal("a bare temporary directory was taken for a repository")
	}
	s := Read(dir)
	if s.Git {
		t.Error("Read claimed a repository where there is none")
	}
	if s.Err != "" {
		t.Errorf("not being a repository was reported as the error %q", s.Err)
	}
	if s.Clean() {
		t.Error("a directory with no repository reported a clean tree")
	}
}

func TestReadSeesAFileAnAgentJustWrote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "test"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git %v: %v: %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := Read(dir)
	if !s.Git {
		t.Fatal("a freshly initialised repository was not recognised")
	}
	if s.Err != "" {
		t.Fatalf("git refused: %s", s.Err)
	}
	if s.Untracked != 1 || len(s.Files) != 1 || s.Files[0].Path != "notes.md" {
		t.Fatalf("status is %+v, want the one untracked file", s)
	}
	if s.Files[0].Touched.IsZero() {
		t.Error("the file has no modification time, so the list cannot be ordered by it")
	}
	if s.Clean() {
		t.Error("a tree with an untracked file reported itself clean")
	}
	// A subdirectory of the work tree is still the work tree.
	sub := filepath.Join(dir, "nested")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if root, ok := Root(sub); !ok || root != s.Root {
		t.Errorf("from a subdirectory the root reads %q (%v), want %q", root, ok, s.Root)
	}
}
