package browse

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Hold the child's pipe handles open without consuming any input. Killing the
// child must interrupt a full synchronous Windows pipe as well as a Unix pipe.
func TestBrowserBlockedPipeHelper(t *testing.T) {
	if os.Getenv("FEATHER_BROWSER_BLOCKED_PIPE_HELPER") != "1" {
		return
	}
	fmt.Println("ready")
	for {
		time.Sleep(time.Hour)
	}
}

func blockedPipeChrome(t *testing.T) (*chrome, *os.File) {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { inR.Close(); inW.Close() })
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { outR.Close(); outW.Close() })
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrowserBlockedPipeHelper$")
	cmd.Env = append(os.Environ(), "FEATHER_BROWSER_BLOCKED_PIPE_HELPER=1")
	cmd.Stdin, cmd.Stdout = inR, outW
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	inR.Close()
	c := &chrome{cmd: cmd, reader: outR, writer: inW, profile: t.TempDir(),
		pending: make(map[int64]chan response), writeGate: make(chan struct{}, 1),
		done: make(chan struct{}), exited: make(chan struct{})}
	go c.wait()
	t.Cleanup(c.stop)
	ready := make(chan string, 1)
	go func() { line, _ := bufio.NewReader(outR).ReadString('\n'); ready <- line }()
	if line := awaitPipeResult(t, ready); line != "ready\n" {
		t.Fatalf("pipe helper startup: %q", line)
	}
	go c.read()
	return c, outW
}

func awaitPipeResult[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("browser pipe did not make progress")
		var zero T
		return zero
	}
}

func waitForPipeCalls(t *testing.T, c *chrome, pending, writing int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		count := len(c.pending)
		c.mu.Unlock()
		if count == pending && len(c.writeGate) == writing {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("browser did not reach %d pending calls and %d active writes", pending, writing)
}

func TestBrowserBlockedWriteKeepsResponsesAndCancellationResponsive(t *testing.T) {
	c, replies := blockedPipeChrome(t)
	first := make(chan error, 1)
	go func() { _, err := c.call(context.Background(), "", "first", nil); first <- err }()
	waitForPipeCalls(t, c, 1, 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	blocked := make(chan error, 1)
	go func() {
		_, err := c.call(ctx, "", "blocked", map[string]any{"text": strings.Repeat("x", 1<<20)})
		blocked <- err
	}()
	waitForPipeCalls(t, c, 2, 1)
	// A complete earlier reply must get through even while the next write is
	// blocked. Holding the pending-response lock across Write deadlocks here.
	if _, err := fmt.Fprint(replies, "{\"id\":1,\"result\":{}}\x00"); err != nil {
		t.Fatal(err)
	}
	if err := awaitPipeResult(t, first); err != nil {
		t.Fatal(err)
	}
	queuedCtx, queuedCancel := context.WithCancel(context.Background())
	queued := make(chan error, 1)
	go func() { _, err := c.call(queuedCtx, "", "queued", nil); queued <- err }()
	waitForPipeCalls(t, c, 2, 1)
	queuedCancel()
	if err := awaitPipeResult(t, queued); !errors.Is(err, context.Canceled) {
		t.Fatalf("queued cancellation = %v", err)
	}
	if c.stopped() {
		t.Fatal("cancelling a queued write closed the active transport")
	}
	cancel()
	if err := awaitPipeResult(t, blocked); !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked cancellation = %v", err)
	}
	awaitPipeResult(t, c.exited)
	waitForPipeCalls(t, c, 0, 0)
}

func TestBrowserCloseReleasesBlockedAndQueuedWrites(t *testing.T) {
	c, _ := blockedPipeChrome(t)
	results := make(chan error, 2)
	go func() {
		_, err := c.call(context.Background(), "", "blocked", map[string]any{"text": strings.Repeat("x", 1<<20)})
		results <- err
	}()
	waitForPipeCalls(t, c, 1, 1)
	go func() { _, err := c.call(context.Background(), "", "queued", nil); results <- err }()
	waitForPipeCalls(t, c, 2, 1)
	stopped := make(chan struct{})
	go func() { c.stop(); close(stopped) }()
	awaitPipeResult(t, stopped)
	for range 2 {
		if err := awaitPipeResult(t, results); err == nil {
			t.Fatal("closed transport accepted a call")
		}
	}
	awaitPipeResult(t, c.exited)
	waitForPipeCalls(t, c, 0, 0)
}
