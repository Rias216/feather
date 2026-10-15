package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadRevisionDetectsSameHeadCountsSizeAndTimestampContentChanges(t *testing.T) {
	root := fixture(t, true)
	path := filepath.Join(root, "tracked.txt")
	stamp := time.Now().Add(-time.Minute)
	write := func(text string) {
		t.Helper()
		writeFixture(t, root, "tracked.txt", text)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	write("first\n")
	first := Read(root)
	before := executeFixture(t, root, Request{Action: "diff", Path: "tracked.txt"})
	write("other\n")
	second := Read(root)
	after, err := Execute(context.Background(), root, Request{Action: "diff", Path: "tracked.txt"})
	if err != nil || first.Err != "" || second.Err != "" || len(first.Files) != 1 || len(second.Files) != 1 {
		t.Fatalf("reads: %v, %v, %v", first, second, err)
	}
	if first.Head != second.Head || first.Files[0].WorkingStats != second.Files[0].WorkingStats || !first.Files[0].Touched.Equal(second.Files[0].Touched) {
		t.Fatal("fixture did not preserve HEAD, line counts and timestamp")
	}
	if first.Revision == 0 || second.Revision <= first.Revision {
		t.Fatal("actual repository reads did not advance the ordering revision")
	}
	if !strings.Contains(before.Diff, "+first") || !strings.Contains(after.Diff, "+other") {
		t.Fatalf("same-count content did not change: %q -> %q", before.Diff, after.Diff)
	}
}
