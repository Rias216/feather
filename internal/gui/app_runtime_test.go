package gui

import (
	"os/exec"
	"testing"
)

func TestAppLabFrontend(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is required for App Lab frontend regression tests")
	}
	if output, err := exec.Command(node, "--test", "testdata/app_lab_runtime.cjs").CombinedOutput(); err != nil {
		t.Fatalf("frontend: %v\n%s", err, output)
	}
}
