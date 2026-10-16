package repo

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func mixedStatusFixture(b *testing.B) (string, Request) {
	b.Helper()
	root := fixture(b, true)
	content := strings.Repeat("unchanged source line for repository loading\n", 1400)
	for i := range 32 {
		writeFixture(b, root, fmt.Sprintf("src/file-%03d.txt", i), content)
	}
	fixtureGit(b, root, "add", ".")
	fixtureGit(b, root, "commit", "--quiet", "-m", "loading fixture")
	for i := range 32 {
		writeFixture(b, root, fmt.Sprintf("src/file-%03d.txt", i), content+"staged\n")
	}
	fixtureGit(b, root, "add", ".")
	for i := range 32 {
		writeFixture(b, root, fmt.Sprintf("src/file-%03d.txt", i), content+"working\n")
		writeFixture(b, root, fmt.Sprintf("new/file-%03d.txt", i), content)
	}
	status := Read(root)
	if status.Err != "" || status.Staged != 32 || status.Changed != 32 || status.Untracked != 32 {
		b.Fatalf("fixture status = %+v", status)
	}
	return root, Request{ExpectedBranch: status.Branch, ExpectedUpstream: status.Upstream, ExpectedHead: status.Head}
}

func BenchmarkReadMixedStatus(b *testing.B) {
	root, _ := mixedStatusFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		status := Read(root)
		if status.Err != "" || len(status.Files) != 64 {
			b.Fatalf("status = %+v", status)
		}
	}
}

// Measure the validation shared by guarded mutations without changing the
// fixture between iterations. The command itself only reads the commit ID.
func BenchmarkMutationGuard(b *testing.B) {
	root, request := mixedStatusFixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := runMutation(context.Background(), root, request, nil, "rev-parse", "--verify", "HEAD"); err != nil {
			b.Fatal(err)
		}
	}
}
