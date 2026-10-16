package browse

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type response struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}
type chrome struct {
	cmd            *exec.Cmd
	reader, writer *os.File
	profile        string
	mu             sync.Mutex
	writeGate      chan struct{}
	pending        map[int64]chan response
	next           atomic.Int64
	done           chan struct{}
	exited         chan struct{}
	once           sync.Once
}

func findChrome() (string, error) {
	for _, name := range []string{"chrome", "chromium", "chromium-browser", "msedge"} {
		if p, e := exec.LookPath(name); e == nil {
			return p, nil
		}
	}
	for _, root := range []string{os.Getenv("PROGRAMFILES"), os.Getenv("PROGRAMFILES(X86)"), os.Getenv("LOCALAPPDATA")} {
		for _, rel := range []string{"Google/Chrome/Application/chrome.exe", "Microsoft/Edge/Application/msedge.exe"} {
			p := filepath.Join(root, filepath.FromSlash(rel))
			if _, e := os.Stat(p); e == nil {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("install Chrome, Chromium, or Edge to use the sidebar browser")
}
func startChrome() (*chrome, error) {
	path, e := findChrome()
	if e != nil {
		return nil, e
	}
	profile, e := os.MkdirTemp("", "feather-browser-")
	if e != nil {
		return nil, e
	}
	inR, inW, e := os.Pipe()
	if e != nil {
		os.RemoveAll(profile)
		return nil, e
	}
	outR, outW, e := os.Pipe()
	if e != nil {
		inR.Close()
		inW.Close()
		os.RemoveAll(profile)
		return nil, e
	}
	cmd := exec.Command(path, "--headless=new", "--remote-debugging-pipe", "--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--user-data-dir="+profile, "about:blank")
	configurePipes(cmd, inR, outW)
	if e = cmd.Start(); e != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		os.RemoveAll(profile)
		return nil, e
	}
	inR.Close()
	outW.Close()
	c := &chrome{cmd: cmd, reader: outR, writer: inW, profile: profile, pending: map[int64]chan response{}, writeGate: make(chan struct{}, 1), done: make(chan struct{}), exited: make(chan struct{})}
	go c.read()
	go c.wait()
	return c, nil
}
func (c *chrome) stopped() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}
func (c *chrome) wait() {
	_ = c.cmd.Wait()
	c.stop()
	// Chromium children can briefly retain Crashpad mappings after the main
	// process exits. Only its reaper removes the profile, retrying those locks
	// within the manager's bounded shutdown wait.
	if err := cleanupBrowserProfile(func() error { return os.RemoveAll(c.profile) }, 2*time.Second); err != nil {
		log.Printf("feather: could not remove browser profile %q: %v", c.profile, err)
	}
	close(c.exited)
}

func cleanupBrowserProfile(remove func() error, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		err := remove()
		if err == nil {
			return nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return err
		}
		time.Sleep(min(25*time.Millisecond, remaining))
	}
}
func (c *chrome) stop() {
	c.once.Do(func() {
		close(c.done)
		if c.cmd != nil && c.cmd.Process != nil {
			c.cmd.Process.Kill()
		}
		c.reader.Close()
		c.writer.Close()
	})
}

// write serializes complete CDP messages without holding the response registry
// lock. Closing the pipe interrupts an in-flight write when Chrome stops reading.
// Input cancellation closes a partially written transport. Preview cancellation
// finishes its message within its deadline; waiting for the gate is cancellable.
func (c *chrome) write(ctx context.Context, message []byte, finishWrite bool) error {
	select {
	case c.writeGate <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return fmt.Errorf("browser closed")
	}
	defer func() { <-c.writeGate }()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.stopped() {
		return fmt.Errorf("browser closed")
	}
	writeContext := ctx
	if finishWrite {
		// A preview can be abandoned at any time. Once its message has started,
		// finish that message rather than corrupting the shared pipe or closing
		// every owner's browser. Its original deadline still bounds the write.
		deadline, ok := ctx.Deadline()
		if !ok {
			deadline = time.Now().Add(15 * time.Second)
		}
		var cancel context.CancelFunc
		writeContext, cancel = context.WithDeadline(context.Background(), deadline)
		defer cancel()
	}
	interrupt := context.AfterFunc(writeContext, c.stop)
	_, err := c.writer.Write(message)
	if !interrupt() {
		// Join a cancellation that has started closing the pipes before returning.
		c.stop()
	}
	if err != nil {
		c.stop()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
func (c *chrome) read() {
	r := bufio.NewReader(c.reader)
	for {
		b, e := r.ReadBytes(0)
		if e != nil {
			c.stop()
			return
		}
		var v response
		if json.Unmarshal(b[:len(b)-1], &v) != nil || v.ID == 0 {
			continue
		}
		c.mu.Lock()
		ch := c.pending[v.ID]
		delete(c.pending, v.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- v
		}
	}
}
func (c *chrome) call(ctx context.Context, session, method string, params any) (json.RawMessage, error) {
	return c.callRequest(ctx, session, method, params, false)
}

// Previews abandon their reply without interrupting an already started write.
// Input retains its original cancellation and uncertain-delivery semantics.
func (c *chrome) callPreview(ctx context.Context, session, method string, params any) (json.RawMessage, error) {
	return c.callRequest(ctx, session, method, params, true)
}

func (c *chrome) callRequest(ctx context.Context, session, method string, params any, finishWrite bool) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.stopped() {
		return nil, fmt.Errorf("browser closed")
	}
	id := c.next.Add(1)
	ch := make(chan response, 1)
	b, e := json.Marshal(map[string]any{"id": id, "method": method, "params": params, "sessionId": session})
	if e != nil {
		return nil, e
	}
	if session == "" {
		b, _ = json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	}
	c.mu.Lock()
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return nil, err
	}
	if c.stopped() {
		c.mu.Unlock()
		return nil, fmt.Errorf("browser closed")
	}
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, id); c.mu.Unlock() }()
	e = c.write(ctx, append(b, 0), finishWrite)
	if e != nil {
		return nil, e
	}
	select {
	case v := <-ch:
		if v.Error != nil {
			return nil, fmt.Errorf("%s", v.Error.Message)
		}
		return v.Result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, fmt.Errorf("browser closed")
	}
}
