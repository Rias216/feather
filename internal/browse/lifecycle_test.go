package browse

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStoppedBrowserRejectsCallsBeforeWriting(t *testing.T) {
	c := &chrome{done: make(chan struct{})}
	close(c.done)
	if _, err := c.call(context.Background(), "old-session", "Input.insertText", map[string]any{"text": "unsafe"}); err == nil || !strings.Contains(err.Error(), "browser closed") {
		t.Fatalf("stopped browser call: %v", err)
	}
}

func TestStoppedBrowserKeepsPassiveRequestsLocal(t *testing.T) {
	dead := &chrome{done: make(chan struct{})}
	close(dead.done)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := &instance{id: "t1", browser: dead, context: "old-context", session: "old-session", tab: Tab{ID: "t1", Open: true, Marks: 3}}
	o := &owner{id: "a", ctx: ctx, cancel: cancel, instances: map[string]*instance{"t1": in}, order: []string{"t1"}, active: "t1"}
	m := &Manager{chrome: dead, owners: map[string]*owner{"a": o}, initErr: fmt.Errorf("browser launch must not be attempted")}
	for _, action := range []string{"click", "eval", "text"} {
		if _, err := m.Do(ctx, "a", Request{Action: action}); err == nil || !strings.Contains(err.Error(), "open the page again") {
			t.Fatalf("%s against lost page: %v", action, err)
		}
	}
	if in.context != "" || in.session != "" || in.tab.Open || in.tab.Marks != 0 {
		t.Fatalf("stale browser state retained: %+v", in)
	}
	frame, err := m.Do(ctx, "a", Request{Action: "frame"})
	if err != nil || frame.(map[string]bool)["closed"] != true {
		t.Fatalf("dead frame: %v, %v", frame, err)
	}
	if _, err := m.Do(ctx, "a", Request{Action: "close"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Do(ctx, "a", Request{Action: "frame"}); err != nil {
		t.Fatal(err)
	}
	if m.chrome != dead || len(o.instances) != 0 {
		t.Fatal("passive requests created a browser or a placeholder tab")
	}
}

func TestBrowserProcessIdentityChangeClearsStaleSessions(t *testing.T) {
	old, replacement := &chrome{}, &chrome{}
	for _, action := range []string{"text", "frame", "open", "navigate", "new"} {
		in := &instance{browser: old, context: "recycled-context", session: "recycled-session", tab: Tab{Open: true, Marks: 4}}
		err := in.bindBrowser(replacement, action)
		if in.context != "" || in.session != "" || in.tab.Open || in.tab.Marks != 0 {
			t.Fatalf("%s retained old process IDs: %+v", action, in)
		}
		opening := action == "open" || action == "navigate" || action == "new"
		if opening && (err != nil || in.browser != replacement) {
			t.Fatalf("%s did not bind replacement: %v", action, err)
		}
		if !opening && (err == nil || in.browser != old) {
			t.Fatalf("%s accepted a replacement for an existing-page action", action)
		}
	}
}

// The child holds a profile file open until stopped, as Chromium does on Windows.
func TestBrowserExitHelper(t *testing.T) {
	if os.Getenv("FEATHER_BROWSER_EXIT_HELPER") != "1" {
		return
	}
	file, err := os.OpenFile(os.Getenv("FEATHER_BROWSER_EXIT_PROFILE"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		os.Exit(2)
	}
	defer file.Close()
	fmt.Println("ready")
	var one [1]byte
	_, _ = os.Stdin.Read(one[:])
}

func TestBrowserProfileCleanupAfterProcessExit(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "profile")
	if err := os.Mkdir(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer inR.Close()
	defer inW.Close()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer outR.Close()
	defer outW.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrowserExitHelper$")
	cmd.Env = append(os.Environ(), "FEATHER_BROWSER_EXIT_HELPER=1", "FEATHER_BROWSER_EXIT_PROFILE="+filepath.Join(profile, "locked"))
	cmd.Stdin, cmd.Stdout = inR, outW
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	inR.Close()
	outW.Close()
	c := &chrome{cmd: cmd, reader: outR, writer: inW, profile: profile, done: make(chan struct{}), exited: make(chan struct{})}
	go c.wait()
	t.Cleanup(c.stop)
	ready := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(outR).ReadString('\n'); ready <- line }()
	select {
	case line := <-ready:
		if strings.TrimSpace(line) != "ready" {
			t.Fatalf("helper did not become ready: %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("helper startup timed out")
	}
	if _, err := os.Stat(profile); err != nil {
		t.Fatalf("profile removed before process exit: %v", err)
	}
	c.stop()
	select {
	case <-c.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("browser process was not reaped")
	}
	if cmd.ProcessState == nil {
		t.Fatal("cleanup completed before process was reaped")
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatalf("temporary profile remains after process exit: %v", err)
	}
}

func TestBrowserRecoveryAcrossOwners(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live-Chrome recovery in -short mode (spawns real Chrome, ~5s)")
	}
	if _, err := findChrome(); err != nil {
		t.Skip(err)
	}
	m := NewManager()
	defer m.Close()
	m.Register("a", "one")
	m.Register("b", "two")
	ctx := context.Background()
	for _, owner := range []string{"a", "b"} {
		if _, err := m.Do(ctx, owner, Request{Action: "open", URL: "about:blank"}); err != nil {
			t.Fatal(err)
		}
	}
	dead := m.chrome
	dead.stop()
	select {
	case <-dead.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("browser did not exit")
	}
	if _, err := m.Do(ctx, "a", Request{Action: "frame"}); err != nil || m.chrome != dead {
		t.Fatalf("passive frame relaunched Chrome: %v", err)
	}
	if _, err := m.Do(ctx, "a", Request{Action: "open", URL: "about:blank"}); err != nil {
		t.Fatal(err)
	}
	if m.chrome == dead {
		t.Fatal("explicit open did not replace stopped browser")
	}
	if _, err := m.Do(ctx, "a", Request{Action: "eval", Expression: "window.recovered=42"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Do(ctx, "b", Request{Action: "eval", Expression: "window.recovered=99"}); err == nil || !strings.Contains(err.Error(), "open the page again") {
		t.Fatalf("old owner's session accepted: %v", err)
	}
	if value, err := m.Do(ctx, "a", Request{Action: "eval", Expression: "window.recovered"}); err != nil || value != float64(42) {
		t.Fatalf("stale session altered recovered owner: %v, %v", value, err)
	}
	if _, err := m.Do(ctx, "b", Request{Action: "open", URL: "about:blank"}); err != nil {
		t.Fatal(err)
	}
	if value, err := m.Do(ctx, "b", Request{Action: "eval", Expression: "window.recovered || null"}); err != nil || value != nil {
		t.Fatalf("recovered owners share page state: %v, %v", value, err)
	}
	m.Close()
	if _, err := os.Stat(m.chrome.profile); !os.IsNotExist(err) {
		t.Fatalf("shutdown retained browser profile: %v", err)
	}
}
