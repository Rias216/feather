//go:build windows

package gui

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWebviewProfileLeases(t *testing.T) {
	base := filepath.Join(t.TempDir(), "feather.exe")
	profile, first, err := reserveWebviewProfile(base)
	if err != nil {
		t.Fatal(err)
	}
	if profile != base {
		t.Fatalf("first profile = %q, want original Wails profile %q", profile, base)
	}
	preferences := filepath.Join(profile, "saved-preferences")
	if err := os.WriteFile(preferences, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if first != 0 {
			windows.CloseHandle(first)
		}
	}()
	var flags uint32
	getHandleInformation := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetHandleInformation")
	if ok, _, err := getHandleInformation.Call(uintptr(first), uintptr(unsafe.Pointer(&flags))); ok == 0 {
		t.Fatal(err)
	}
	if flags&windows.HANDLE_FLAG_INHERIT != 0 {
		t.Fatal("children must not inherit the profile lease")
	}

	// Competing startups must atomically acquire different profiles.
	type lease struct {
		profile string
		handle  windows.Handle
		err     error
	}
	leases := make([]lease, 8)
	var wg sync.WaitGroup
	for i := range leases {
		wg.Go(func() {
			leases[i].profile, leases[i].handle, leases[i].err = reserveWebviewProfile(base)
		})
	}
	wg.Wait()
	seen := map[string]bool{base: true}
	for _, lease := range leases {
		if lease.handle != 0 {
			defer windows.CloseHandle(lease.handle)
		}
		if lease.err != nil {
			t.Error(lease.err)
		} else if seen[lease.profile] {
			t.Errorf("instances share profile %q", lease.profile)
		}
		seen[lease.profile] = true
	}
	if err := windows.CloseHandle(first); err != nil {
		t.Fatal(err)
	}
	first = 0
	reused, handle, err := reserveWebviewProfile(base)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if reused != base {
		t.Fatalf("released profile was not reused: %q", reused)
	}
	if data, err := os.ReadFile(preferences); err != nil || string(data) != "keep" {
		t.Fatalf("preferences lost: %q, %v", data, err)
	}
}

func TestWebviewProfileLeaseReleasedAfterForcedExit(t *testing.T) {
	base := filepath.Join(t.TempDir(), "profile")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWebviewProfileLeaseHelper$")
	cmd.Env = append(os.Environ(), "FEATHER_TEST_PROFILE_LEASE="+base)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != base {
		t.Fatalf("profile helper startup: %q, %v", line, err)
	}
	other, handle, err := reserveWebviewProfile(base)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if other == base {
		t.Fatal("running instance's profile was shared")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	reused, handle, err := reserveWebviewProfile(base)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	if reused != base {
		t.Fatalf("forced exit left a stale lease: %q; %s", reused, stderr.String())
	}
}

func TestWebviewProfileLeaseHelper(t *testing.T) {
	base := os.Getenv("FEATHER_TEST_PROFILE_LEASE")
	if base == "" {
		return
	}
	profile, handle, err := reserveWebviewProfile(base)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	fmt.Println(profile)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestWebviewProfileLeaseReportsInvalidDirectory(t *testing.T) {
	base := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(base, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, handle, err := reserveWebviewProfile(base); err == nil || handle != 0 {
		t.Fatalf("invalid profile directory: handle=%v, error=%v", handle, err)
	}
}
