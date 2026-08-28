package gui

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFrontendRuntime(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is unavailable")
	}
	path := filepath.Join(t.TempDir(), "app.js")
	if err := os.WriteFile(path, []byte(read(t, "app.js")), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, filepath.Join("testdata", "frontend_runtime.cjs"), path).CombinedOutput()
	if err != nil {
		t.Fatalf("frontend behavior: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}
