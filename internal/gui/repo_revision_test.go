package gui

import (
	"testing"

	"github.com/Rias216/feather/internal/repo"
)

func TestRepoStateSerializesRevisionWithoutJavaScriptPrecisionLoss(t *testing.T) {
	const revision = uint64(1<<63 + 123)
	status := repo.Status{Git: true, Root: "/work", Revision: revision}
	if got := repoState(status).Revision; got != "9223372036854775931" {
		t.Fatalf("revision = %q", got)
	}
	status.Err = "read failed"
	if got := repoState(status).Revision; got != "9223372036854775931" {
		t.Fatal("an error lost its read-order provenance")
	}
}
