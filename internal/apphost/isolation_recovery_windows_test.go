//go:build windows

package apphost

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistentPackageRecoversAfterPartialCopy(t *testing.T) {
	source := t.TempDir()
	executable := filepath.Join(source, "a.exe")
	if err := os.WriteFile(executable, []byte("application"), 0600); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(source, "z-large.bin")
	f, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(513 << 20); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	workspace, err := createPrivateWorkspaceAt(filepath.Join(t.TempDir(), "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.close()
	if _, err := workspace.executable(context.Background(), executable, source); err == nil {
		t.Fatal("oversized package accepted")
	}
	if err := os.Remove(oversized); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "z-resource.dat"), []byte("required dependency"), 0600); err != nil {
		t.Fatal(err)
	}
	staged, err := workspace.executable(context.Background(), executable, source)
	if err != nil {
		t.Fatal("retry could not recover:", err)
	}
	if data, err := os.ReadFile(filepath.Join(filepath.Dir(staged), "z-resource.dat")); err != nil || string(data) != "required dependency" {
		t.Fatalf("partial installation reused: %q %v", data, err)
	}
}
