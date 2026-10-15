package repo

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestNumstatPreservesUnusualPathsAndBinary(t *testing.T) {
	counts := parseNumstat([]byte("12\t3\tsrc/space and\ttab\nfile.go\x00-\t-\timage.png\x000\t0\tempty.txt\x00"))
	if counts["src/space and\ttab\nfile.go"] != (LineStats{Added: 12, Removed: 3, Known: true}) || counts["image.png"] != (LineStats{Binary: true}) || !counts["empty.txt"].Known {
		t.Fatalf("numstat = %+v", counts)
	}
}

func TestLineCountsKeepWorkingAndStagedVersionsSeparate(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "staged\nextra\n")
	fixtureGit(t, root, "add", "tracked.txt")
	writeFixture(t, root, "tracked.txt", "working\nextra\nlast\nanother\n")
	writeFixture(t, root, "new.txt", "new\nlast without newline")
	writeFixture(t, root, "binary.dat", "before\x00after")
	writeFixture(t, root, "empty.txt", "")
	status := Read(root)
	if status.Err != "" || len(status.Files) != 4 {
		t.Fatalf("status = %+v", status)
	}
	for _, f := range status.Files {
		switch f.Path {
		case "tracked.txt":
			if f.StagedStats != (LineStats{Added: 2, Removed: 1, Known: true}) || f.WorkingStats != (LineStats{Added: 3, Removed: 1, Known: true}) {
				t.Fatalf("partial counts = %+v", f)
			}
		case "new.txt":
			if f.WorkingStats != (LineStats{Added: 2, Known: true}) {
				t.Fatalf("untracked counts = %+v", f)
			}
		case "binary.dat":
			if !f.WorkingStats.Binary || f.WorkingStats.Known {
				t.Fatalf("binary counts = %+v", f)
			}
		case "empty.txt":
			if f.WorkingStats != (LineStats{Known: true}) {
				t.Fatalf("empty counts = %+v", f)
			}
		}
	}
}

func TestRenamedFileCountsMatchBothDiffPaths(t *testing.T) {
	root := fixture(t, true)
	fixtureGit(t, root, "mv", "tracked.txt", "renamed file.txt")
	status := Read(root)
	if len(status.Files) != 1 || status.Files[0].StagedStats != (LineStats{Added: 1, Removed: 1, Known: true}) {
		t.Fatalf("rename counts = %+v", status)
	}
}

func TestImportanceUsesProjectRoleInsteadOfModificationTime(t *testing.T) {
	files := []File{{Path: "vendor/main.go"}, {Path: "README.md"}, {Path: "src/api_test.go"}, {Path: "style.css"}, {Path: "go.mod"}, {Path: "internal/gui/gui.go"}, {Path: "cmd/main.go"}, {Path: "conflict.txt", Code: "U"}}
	sortByImportance(files)
	var got []string
	for _, f := range files {
		got = append(got, f.Path)
	}
	want := []string{"conflict.txt", "cmd/main.go", "internal/gui/gui.go", "go.mod", "style.css", "src/api_test.go", "README.md", "vendor/main.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("importance order = %v, want %v", got, want)
	}
}

func TestLineStatsIgnoreChangesBeyondDisplayLimit(t *testing.T) {
	root := fixture(t, false)
	for i := range fileLimit + 1 {
		writeFixture(t, root, fmt.Sprintf("file-%03d.txt", i), "base\n")
	}
	fixtureGit(t, root, "add", ".")
	fixtureGit(t, root, "commit", "--quiet", "-m", "many files")
	for i := range fileLimit + 1 {
		writeFixture(t, root, fmt.Sprintf("file-%03d.txt", i), "base\nnew\n")
	}
	// An omitted path has an unavailable index blob. A whole-repository diff
	// fails on it; decorating the retained rows must still succeed.
	omitted := fmt.Sprintf("file-%03d.txt", fileLimit)
	fixtureGit(t, root, "update-index", "--cacheinfo", "100644", strings.Repeat("a", 40), omitted)
	status := Read(root)
	if status.Err != "" || status.Total() != fileLimit+1 || len(status.Files) != fileLimit {
		t.Fatalf("status = %+v", status)
	}
	for _, f := range status.Files {
		if f.Path == omitted || f.WorkingStats != (LineStats{Added: 1, Known: true}) {
			t.Fatalf("retained file = %+v", f)
		}
	}
}

func TestLineStatsBatchLongLiteralPathsAndRenames(t *testing.T) {
	root := fixture(t, false)
	var paths []string
	for i := range 120 {
		path := fmt.Sprintf("%s-%03d[ab].txt", strings.Repeat("path", 23), i)
		paths = append(paths, path)
		writeFixture(t, root, path, "base\n")
	}
	fixtureGit(t, root, "add", ".")
	fixtureGit(t, root, "commit", "--quiet", "-m", "long literal paths")
	for _, path := range paths {
		writeFixture(t, root, path, "staged\nextra\n")
	}
	fixtureGit(t, root, "add", ".")
	for _, path := range paths {
		writeFixture(t, root, path, "working\nextra\nlast\n")
	}
	original := paths[len(paths)-1]
	renamed := "--renamed[ab].txt"
	fixtureGit(t, root, "mv", "--", original, renamed)
	// Work on explicit rows to exercise each batch without relying on status's
	// rename similarity heuristic for the edited files.
	var files []File
	for _, path := range paths[:len(paths)-1] {
		files = append(files, File{Path: path, Code: "M", Staged: true, Unstaged: true, WorktreeCode: "M"})
	}
	files = append(files, File{Path: renamed, OriginalPath: original, Code: "R", Staged: true, Unstaged: true, WorktreeCode: "M"})
	if len(numstatPathBatches(files, false)) < 2 {
		t.Fatal("fixture does not exercise multiple path batches")
	}
	readLineStats(context.Background(), root, files)
	for _, f := range files {
		wantStaged := LineStats{Added: 2, Removed: 1, Known: true}
		if f.StagedStats != wantStaged || f.WorkingStats != (LineStats{Added: 2, Removed: 1, Known: true}) {
			t.Fatalf("batched counts = %+v", f)
		}
	}
}

func TestLineStatsCancellationKeepsCountsUnknown(t *testing.T) {
	root := fixture(t, true)
	writeFixture(t, root, "tracked.txt", "new\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	files := []File{{Path: "tracked.txt", Code: "M", Unstaged: true, WorktreeCode: "M"}}
	readLineStats(ctx, root, files)
	if files[0].WorkingStats.Known {
		t.Fatalf("cancelled counts = %+v", files[0])
	}
}

func BenchmarkReadLineStatsDisplayLimit(b *testing.B) {
	root := fixture(b, false)
	content := strings.Repeat("constant unchanged source code line for the benchmark\n", 1400)
	for i := range 800 {
		writeFixture(b, root, fmt.Sprintf("file-%04d.txt", i), content)
	}
	fixtureGit(b, root, "add", ".")
	fixtureGit(b, root, "commit", "--quiet", "-m", "decoration benchmark")
	var files []File
	for i := range 800 {
		path := fmt.Sprintf("file-%04d.txt", i)
		writeFixture(b, root, path, content+"new line\n")
		if i < fileLimit {
			files = append(files, File{Path: path, Code: "M", Unstaged: true, WorktreeCode: "M"})
		}
	}
	b.ResetTimer()
	for b.Loop() {
		readLineStats(context.Background(), root, files)
		if files[0].WorkingStats != (LineStats{Added: 1, Known: true}) {
			b.Fatal(files[0].WorkingStats)
		}
	}
}

func TestNumstatPathBatchesStayBoundedAndExcludeOtherVersions(t *testing.T) {
	var files []File
	for i := range 12 {
		files = append(files, File{Path: fmt.Sprintf("%s-%d", strings.Repeat("x", 2000), i), Code: "M", Unstaged: true, WorktreeCode: "M"})
	}
	files = append(files, files[0],
		File{Path: "staged-only", Code: "M", Staged: true},
		File{Path: "untracked", Code: "?", Unstaged: true, WorktreeCode: "?"},
		File{Path: "conflicted", Code: "U", Unstaged: true, WorktreeCode: "U"},
		File{Path: strings.Repeat("z", numstatPathBudget), Code: "M", Unstaged: true, WorktreeCode: "M"})
	seen := map[string]bool{}
	batches := numstatPathBatches(files, false)
	if len(batches) < 2 {
		t.Fatal("long paths were not batched")
	}
	for _, batch := range batches {
		size := 0
		for _, path := range batch {
			size += 2*len(path) + 3
			if seen[path] || path == "staged-only" || path == "untracked" || path == "conflicted" {
				t.Fatalf("unexpected or duplicate path %q", path)
			}
			seen[path] = true
		}
		if len(batch) == 0 || size > numstatPathBudget {
			t.Fatalf("unsafe batch: %d paths, %d budget units", len(batch), size)
		}
	}
	if len(seen) != 12 {
		t.Fatalf("selected %d paths, want 12", len(seen))
	}
	oversized := []File{files[len(files)-1]}
	readLineStats(context.Background(), "", oversized)
	if oversized[0].WorkingStats.Known {
		t.Fatal("an unqueryable path was reported as zero changed lines")
	}
}
