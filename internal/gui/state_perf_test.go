package gui

import (
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/repo"
)

func TestRepoStateFileListShapeAndLimit(t *testing.T) {
	for _, count := range []int{0, 1, changeLimit, changeLimit + 1} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			status := repo.Status{Git: true, Changed: count}
			for i := range count {
				status.Files = append(status.Files, repo.File{
					Path: "internal/pkg/file_" + strconv.Itoa(i) + ".go", Code: "R", Staged: true, Unstaged: true,
					IndexCode: "R", WorktreeCode: "M", OriginalPath: "old/file.go",
					WorkingStats: repo.LineStats{Known: true, Added: i, Removed: 2},
					StagedStats:  repo.LineStats{Known: true, Binary: true},
				})
			}
			out := repoState(status)
			if len(out.Files) != min(count, changeLimit) || out.Total != count || out.FilesTruncated != (count > changeLimit) {
				t.Fatalf("file count = %d, total = %d, truncated = %v", len(out.Files), out.Total, out.FilesTruncated)
			}
			for i, got := range out.Files {
				file := status.Files[i]
				want := repoFileOut{
					Path: file.Path, Name: "file_" + strconv.Itoa(i) + ".go", Dir: "internal/pkg", Code: "R",
					Staged: true, Unstaged: true, IndexCode: "R", WorktreeCode: "M", OriginalPath: "old/file.go",
					WorkingStats: file.WorkingStats, StagedStats: file.StagedStats,
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("file %d = %+v, want %+v", i, got, want)
				}
			}
			data, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct{ Files json.RawMessage }
			if err := json.Unmarshal(data, &wire); err != nil {
				t.Fatal(err)
			}
			if count == 0 && (out.Files != nil || string(wire.Files) != "null") {
				t.Fatalf("empty files changed wire representation: %s", wire.Files)
			}
			if count > 0 && wire.Files[0] != '[' {
				t.Fatalf("files are not an array: %s", wire.Files)
			}
		})
	}
}

func largeStateRepo() repo.Status {
	status := repo.Status{Git: true, Root: "/workspace/feather", Branch: "main", Head: "0123456789abcdef", Revision: 42, Changed: changeLimit}
	for i := range changeLimit {
		status.Files = append(status.Files, repo.File{
			Path: "internal/package/component_" + strconv.Itoa(i) + ".go", Code: "M", Unstaged: true,
			IndexCode: " ", WorktreeCode: "M", Touched: time.Now().Add(-5 * time.Minute),
			WorkingStats: repo.LineStats{Known: true, Added: 20, Removed: 3},
		})
	}
	return status
}

func BenchmarkRepoStateLarge(b *testing.B) {
	status := largeStateRepo()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		repoState(status)
	}
}

// Include the unchanged JSON delivery payload so allocation improvements are
// also measured in the context of the full Go-to-WebView snapshot.
func BenchmarkBridgeStateLargeRepo(b *testing.B) {
	bridge := benchmarkBridge(b)
	status := largeStateRepo()
	bridge.state()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		state := bridge.state()
		state.Sidebar.Repo = repoState(status)
		if _, err := json.Marshal(state); err != nil {
			b.Fatal(err)
		}
	}
}
