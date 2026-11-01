//go:build windows

package apphost

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPrivatePackageExcludesOpenHostLogs(t *testing.T) {
	root := t.TempDir()
	for name, contents := range map[string]string{"app.exe": "executable", "modules/runtime.dll": "dependency", "modules/runtime.log": "private host diagnostics"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	log, _ := windows.UTF16PtrFromString(filepath.Join(root, "modules", "runtime.log"))
	writer, err := windows.CreateFile(log, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(writer)
	c, err := createPrivateWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	staged, err := c.executable(t.Context(), filepath.Join(root, "app.exe"), root)
	if err != nil {
		t.Fatal("an open host log prevented package staging:", err)
	}
	code := filepath.Dir(staged)
	if data, err := os.ReadFile(filepath.Join(code, "modules", "runtime.dll")); err != nil || string(data) != "dependency" {
		t.Fatal("dependency was not copied", err)
	}
	if _, err := os.Stat(filepath.Join(code, "modules", "runtime.log")); !os.IsNotExist(err) {
		t.Fatal("host diagnostic data was copied into the isolated app", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "modules", "runtime.log")); err != nil || string(data) != "private host diagnostics" {
		t.Fatal("host log was modified", err)
	}
}

func TestPrivatePackageErrorNamesLockedDependency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.dll")
	if err := os.WriteFile(path, []byte("runtime"), 0o600); err != nil {
		t.Fatal(err)
	}
	name, _ := windows.UTF16PtrFromString(path)
	writer, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(writer)
	_, err = openIsolationSource(path)
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || !strings.Contains(err.Error(), path) {
		t.Fatal("locked dependency error omitted the source or cause", err)
	}
}
