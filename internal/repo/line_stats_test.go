package repo

import (
	"reflect"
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
