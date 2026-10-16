package browse

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func browserInputFixture(tb testing.TB) *Manager {
	tb.Helper()
	if testing.Short() {
		tb.Skip("skipping live-Chrome input in -short mode")
	}
	if _, err := findChrome(); err != nil {
		tb.Skip(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<title>Before input</title><input id="text" autofocus oninput="document.title=String(this.value.length)"><div style="height:2000px">Input fixture</div>`)
	}))
	tb.Cleanup(server.Close)
	m := NewManager()
	tb.Cleanup(m.Close)
	m.Register("input", "input")
	if _, err := m.Do(context.Background(), "input", Request{Action: "open", URL: server.URL}); err != nil {
		tb.Fatal(err)
	}
	if _, err := m.Do(context.Background(), "input", Request{Action: "eval", Expression: `new Promise(resolve=>{const focus=()=>{const e=document.querySelector('#text');if(e){e.focus();resolve(true)}else setTimeout(focus,10)};focus()})`}); err != nil {
		tb.Fatal(err)
	}
	return m
}

func TestLiveBrowserInputSkipsMetadataUntilPreview(t *testing.T) {
	m := browserInputFixture(t)
	ctx := context.Background()
	before := m.chrome.next.Load()
	for _, request := range []Request{
		{Action: "text", Text: "héllo"},
		{Action: "key", Key: "ArrowLeft"},
		{Action: "text", Text: "Ω"},
		{Action: "pointer", Kind: "mouseMoved", Button: "none", X: 10, Y: 10},
		{Action: "scroll", Y: 20},
	} {
		if _, err := m.DoInput(ctx, "input", request); err != nil {
			t.Fatal(request.Action, err)
		}
	}
	if calls := m.chrome.next.Load() - before; calls != 6 {
		t.Fatalf("five input requests used %d CDP calls, want six input calls and no metadata reads", calls)
	}
	if title := m.Tabs()[0].Title; title != "Before input" {
		t.Fatalf("input unexpectedly refreshed metadata: %q", title)
	}
	if _, err := m.Do(ctx, "input", Request{Action: "frame"}); err != nil {
		t.Fatal(err)
	}
	if title := m.Tabs()[0].Title; title != "6" {
		t.Fatalf("preview did not refresh metadata: %q", title)
	}
	value, err := m.Do(ctx, "input", Request{Action: "eval", Expression: `document.querySelector('#text').value`})
	if err != nil || value != "héllΩo" {
		t.Fatalf("input ordering or Unicode changed: %v, %v", value, err)
	}
	if _, err := m.Do(ctx, "input", Request{Action: "text", Text: "!"}); err != nil {
		t.Fatal(err)
	}
	if title := m.Tabs()[0].Title; title != "7" {
		t.Fatalf("ordinary agent input lost its metadata refresh: %q", title)
	}
	before = m.chrome.next.Load()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := m.DoInput(cancelled, "input", Request{Action: "text", Text: "discard"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled input = %v", err)
	}
	if _, err := m.DoInput(ctx, "input", Request{Action: "open", URL: "about:blank"}); err == nil {
		t.Fatal("non-input action accepted by the live input path")
	}
	if _, err := m.DoInput(ctx, "input", Request{Action: "pointer", Kind: "invalid"}); err == nil {
		t.Fatal("invalid pointer accepted")
	}
	if m.chrome.next.Load() != before {
		t.Fatal("cancelled or invalid input reached Chrome")
	}
	m.Revoke("input")
	if _, err := m.DoInput(ctx, "input", Request{Action: "text", Text: "revoked"}); err == nil {
		t.Fatal("revoked owner accepted input")
	}
}

func previewPipeChrome(t *testing.T, readGate <-chan struct{}) (*chrome, <-chan struct{}, <-chan struct{}) {
	t.Helper()
	requestReader, requestWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { requestReader.Close(); requestWriter.Close() })
	responseReader, responseWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { responseReader.Close(); responseWriter.Close() })
	c := &chrome{reader: responseReader, writer: requestWriter,
		pending: make(map[int64]chan response), writeGate: make(chan struct{}, 1),
		done: make(chan struct{}), exited: make(chan struct{})}
	close(c.exited) // This fixture owns pipes rather than a browser process.
	written := make(chan struct{}, 1)
	writeStarted := make(chan struct{})
	serverDone, readerDone := make(chan struct{}), make(chan struct{})
	go func() { defer close(readerDone); c.read() }()
	go func() {
		defer close(serverDone)
		reader := bufio.NewReader(requestReader)
		if _, err := reader.Peek(1); err != nil {
			return
		}
		close(writeStarted)
		if readGate != nil {
			select {
			case <-readGate:
			case <-c.done:
				return
			}
		}
		for {
			packet, err := reader.ReadBytes(0)
			if err != nil {
				return
			}
			var command struct {
				ID        int64                 `json:"id"`
				Method    string                `json:"method"`
				SessionID string                `json:"sessionId"`
				Params    struct{ Text string } `json:"params"`
			}
			if err := json.Unmarshal(packet[:len(packet)-1], &command); err != nil {
				t.Error(err)
				return
			}
			if command.Method == "Page.captureScreenshot" || command.Method == "Runtime.evaluate" {
				select {
				case written <- struct{}{}:
				case <-c.done:
					return
				}
				continue // Hold the preview reply until its caller cancels.
			}
			if command.Method != "Input.insertText" || command.SessionID != "session" || command.Params.Text != "after cancellation" {
				t.Errorf("unexpected command after preview: %+v", command)
			}
			if _, err := fmt.Fprintf(responseWriter, "{\"id\":%d,\"result\":{}}\x00", command.ID); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		c.stop()
		requestReader.Close()
		responseWriter.Close()
		awaitPipeResult(t, serverDone)
		awaitPipeResult(t, readerDone)
	})
	return c, written, writeStarted
}

func TestCancelledBrowserPreviewKeepsPageAndInputUsable(t *testing.T) {
	c, written, _ := previewPipeChrome(t, nil)
	ownerCtx, ownerCancel := context.WithCancel(context.Background())
	defer ownerCancel()
	in := &instance{id: "t1", browser: c, context: "context", session: "session", tab: Tab{ID: "t1", Open: true, Error: "previous page notice", Width: 640, Height: 480}}
	o := &owner{id: "input", ctx: ownerCtx, cancel: ownerCancel, active: "t1", order: []string{"t1"}, instances: map[string]*instance{"t1": in}}
	o.publish()
	m := &Manager{chrome: c, owners: map[string]*owner{"input": o}}
	t.Cleanup(m.Close)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frame := make(chan error, 1)
	go func() { _, err := m.Do(ctx, "input", Request{Action: "frame"}); frame <- err }()
	// Registry membership alone can be observed before the write starts. Read
	// the complete command first, then wait for its writer to release the gate.
	awaitPipeResult(t, written)
	waitForPipeCalls(t, c, 1, 0)
	cancel()
	if err := awaitPipeResult(t, frame); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preview = %v", err)
	}
	if notice := m.Tabs()[0].Error; notice != "previous page notice" {
		t.Fatalf("cancelled preview changed the page's error: %q", notice)
	}
	input := make(chan error, 1)
	go func() {
		_, err := m.DoInput(context.Background(), "input", Request{Action: "text", Text: "after cancellation"})
		input <- err
	}()
	if err := awaitPipeResult(t, input); err != nil {
		t.Fatalf("preview cancellation blocked subsequent input: %v", err)
	}
	if calls := c.next.Load(); calls != 2 {
		t.Fatalf("preview and following input made %d calls; a request was replayed or metadata was read", calls)
	}
}

func TestPreviewCancellationDuringWritePreservesTransport(t *testing.T) {
	readGate := make(chan struct{})
	c, written, writeStarted := previewPipeChrome(t, readGate)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := c.callPreview(ctx, "session", "Runtime.evaluate", map[string]any{"expression": strings.Repeat(" ", 1<<20)})
		result <- err
	}()
	awaitPipeResult(t, writeStarted)
	waitForPipeCalls(t, c, 1, 1)
	cancel()
	select {
	case <-c.done:
		t.Fatal("cancelling an in-flight preview write closed the browser transport")
	case <-time.After(25 * time.Millisecond):
	}
	close(readGate)
	awaitPipeResult(t, written)
	if err := awaitPipeResult(t, result); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preview write = %v", err)
	}
	if _, err := c.call(context.Background(), "session", "Input.insertText", map[string]any{"text": "after cancellation"}); err != nil {
		t.Fatalf("completed preview write left transport unusable: %v", err)
	}
	if c.stopped() || c.next.Load() != 2 {
		t.Fatal("preview cancellation closed the transport or replayed a command")
	}
}

func TestPreviewWriteStillHonorsDeadline(t *testing.T) {
	c, _, writeStarted := previewPipeChrome(t, make(chan struct{}))
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := c.callPreview(ctx, "session", "Runtime.evaluate", map[string]any{"expression": strings.Repeat(" ", 1<<20)})
		result <- err
	}()
	awaitPipeResult(t, writeStarted)
	waitForPipeCalls(t, c, 1, 1)
	if err := awaitPipeResult(t, result); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stalled preview write = %v", err)
	}
	if !c.stopped() {
		t.Fatal("a partial write survived its transport deadline")
	}
}

func BenchmarkBrowserLiveInput(b *testing.B) {
	m := browserInputFixture(b)
	ctx := context.Background()
	for _, fast := range []bool{false, true} {
		name := "with_metadata"
		deliver := m.Do
		if fast {
			name, deliver = "live_input", m.DoInput
		}
		b.Run(name, func(b *testing.B) {
			if _, err := m.Do(ctx, "input", Request{Action: "eval", Expression: `document.querySelector('#text').value='';document.querySelector('#text').focus()`}); err != nil {
				b.Fatal(err)
			}
			before := m.chrome.next.Load()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := deliver(ctx, "input", Request{Action: "text", Text: "x"}); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(m.chrome.next.Load()-before)/float64(b.N), "cdp/op")
			value, err := m.Do(ctx, "input", Request{Action: "eval", Expression: `document.querySelector('#text').value`})
			if err != nil || value != strings.Repeat("x", b.N) {
				b.Fatalf("input contents did not match %d deliveries: %v", b.N, err)
			}
		})
	}
}
