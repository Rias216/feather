package gui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"runtime"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

func creditBridge(t *testing.T) *bridge {
	t.Helper()
	b := benchmarkBridge(t)
	b.started = make(chan struct{})
	if !b.beginOutput("viewer") {
		t.Fatal("viewer rejected")
	}
	t.Cleanup(b.stopOutput)
	return b
}

func waitOutput(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("output flow did not progress")
		}
		time.Sleep(time.Millisecond)
	}
}

func outputUsed(b *bridge) uint64 { b.outMu.Lock(); defer b.outMu.Unlock(); return b.output.used }

func TestOutputFlowCreditTracksParsedBytesAndPreservesPrefix(t *testing.T) {
	b := creditBridge(t)
	done := make(chan struct{})
	defer close(done)
	pattern := []byte("\x1b[31mfull line\x1b[0m\r\n")
	transcript := bytes.Repeat(pattern, (outputPaneLimit+outputChunkLimit)/len(pattern)+1)[:outputPaneLimit+outputChunkLimit]
	finished := make(chan struct{})
	go func() { b.onPaneOutput(1001, 1, transcript, done); close(finished) }()
	waitOutput(t, func() bool { return outputUsed(b) == outputPaneLimit })
	select {
	case <-finished:
		t.Fatal("producer crossed its credit limit")
	default:
	}
	var received []byte
	var last dataOut
	b.emitEvent = func(name string, value any) {
		if name != "feather:data" {
			return
		}
		last = value.(dataOut)
		data, err := base64.StdEncoding.DecodeString(last.Base64)
		if err != nil {
			t.Fatal(err)
		}
		received = append(received, data...)
	}
	b.flush(false)
	if last.End != outputPaneLimit || last.Viewer != "viewer" {
		t.Fatalf("wire credit: %+v", last)
	}
	if outputUsed(b) != outputPaneLimit {
		t.Fatal("event emission released credit before parsing")
	}
	// Duplicate, stale, wrong-viewer and future ACKs cannot mint capacity.
	for _, ack := range []struct {
		viewer          string
		generation, end uint64
	}{
		{"old-viewer", 1, last.End}, {"viewer", 2, last.End}, {"viewer", 1, last.End + 1},
	} {
		b.acknowledgeOutput(ack.viewer, 1001, ack.generation, ack.end, false)
	}
	if outputUsed(b) != outputPaneLimit {
		t.Fatal("invalid ACK released capacity")
	}
	if !b.beginOutput("viewer") || b.beginOutput("replacement") {
		t.Fatal("readiness reset parser ownership")
	}
	if outputUsed(b) != outputPaneLimit {
		t.Fatal("readiness reset outstanding bytes")
	}
	// A parser may acknowledge a prefix of a coalesced event.
	b.acknowledgeOutput("viewer", 1001, 1, outputChunkLimit, false)
	waitOutput(t, func() bool { return outputUsed(b) == uint64(len(transcript)-outputChunkLimit) })
	b.acknowledgeOutput("viewer", 1001, 1, outputChunkLimit, false)
	b.acknowledgeOutput("viewer", 1001, 1, last.End, false)
	waitOutput(t, func() bool {
		select {
		case <-finished:
			return true
		default:
			return false
		}
	})
	b.flush(false)
	b.acknowledgeOutput("viewer", 1001, 1, last.End, false)
	if !bytes.Equal(received, transcript) || outputUsed(b) != 0 {
		t.Fatalf("transcript/credit mismatch: got %d want %d used %d", len(received), len(transcript), outputUsed(b))
	}
}

func TestOutputFlowGlobalSaturationDoesNotBlockControlOrTeardown(t *testing.T) {
	b := creditBridge(t)
	// Fill the global quota with independently bounded panes.
	for id := tiling.ID(1); id <= outputTotalLimit/outputPaneLimit; id++ {
		b.onPaneOutput(id, 1, make([]byte, outputPaneLimit), nil)
	}
	if outputUsed(b) != outputTotalLimit {
		t.Fatal("global quota was not saturated")
	}
	cancelled := make(chan struct{})
	finished := make(chan struct{})
	go func() { b.onPaneOutput(1001, 1, []byte("waiting for global credit"), cancelled); close(finished) }()
	// A full ordinary command queue must not delay a parser ACK.
	b.commands = make(chan func(), 1)
	b.commands <- func() {}
	b.outMu.Lock()
	b.output.streams[1].sent = outputPaneLimit
	b.outMu.Unlock()
	b.onMessage(nil, `{"t":"outputAck","viewer":"viewer","id":1,"generation":1,"end":1}`, nil)
	if outputUsed(b) != outputTotalLimit-1 {
		t.Fatal("ACK waited for the session command queue")
	}
	close(cancelled)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("cancelled producer remained blocked by global quota")
	}
	// Releasing one closed pane allows another pane to progress.
	b.closeOutput(1)
	b.onPaneOutput(1002, 1, []byte("responsive"), nil)
	// Shutdown wakes every remaining blocked producer without any parser ACK.
	stopped := make(chan struct{})
	go func() { b.onPaneOutput(2, 1, []byte("blocked by per-pane quota"), nil); close(stopped) }()
	b.stopOutput()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("shutdown left producer blocked")
	}
	if outputUsed(b) != 0 {
		t.Fatal("shutdown retained output credit")
	}
}

func TestOutputFlowRestartDropsOldCreditAndRejectsLateAck(t *testing.T) {
	b := creditBridge(t)
	oldDone := make(chan struct{})
	b.onPaneOutput(1001, 1, make([]byte, outputPaneLimit), oldDone)
	finished := make(chan struct{})
	go func() { b.onPaneOutput(1001, 1, []byte("old"), oldDone); close(finished) }()
	close(oldDone)
	b.closeOutput(1001)
	b.onPaneOutput(1001, 2, []byte("new"), nil)
	b.outMu.Lock()
	b.output.streams[1001].sent = 3
	b.outMu.Unlock()
	b.acknowledgeOutput("viewer", 1001, 1, outputPaneLimit, false)
	if outputUsed(b) != 3 {
		t.Fatal("late ACK credited the replacement parser")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("restart did not cancel old producer")
	}
	b.acknowledgeOutput("viewer", 1001, 2, 3, true)
	failedDone := make(chan struct{})
	failedFinished := make(chan struct{})
	go func() { b.onPaneOutput(1001, 2, []byte("not silently dropped"), failedDone); close(failedFinished) }()
	select {
	case <-failedFinished:
		t.Fatal("failed parser kept accepting output")
	case <-time.After(20 * time.Millisecond):
	}
	close(failedDone)
	select {
	case <-failedFinished:
	case <-time.After(time.Second):
		t.Fatal("failed parser prevented cancellation")
	}
}

func TestOutputFlowReadinessPrecedesSeedAndRepeatedHelloIsIdempotent(t *testing.T) {
	b := benchmarkBridge(t)
	b.started = make(chan struct{})
	seeded := make(chan struct{})
	b.seed = func() error {
		b.onPaneOutput(1001, 1, []byte("first byte before first state"), nil)
		close(seeded)
		return nil
	}
	var prefix []byte
	b.emitEvent = func(name string, value any) {
		if name == "feather:data" {
			data := value.(dataOut)
			prefix, _ = base64.StdEncoding.DecodeString(data.Base64)
			b.acknowledgeOutput(data.Viewer, tiling.ID(data.ID), data.Generation, data.End, false)
		}
	}
	loopDone := make(chan struct{})
	go func() { b.loop(); close(loopDone) }()
	defer func() {
		b.stopOutput()
		select {
		case b.commands <- func() { b.session().Quit = true }:
		case <-loopDone:
		}
		<-loopDone
	}()
	select {
	case <-seeded:
		t.Fatal("seed ran before the listener's hello")
	case <-time.After(20 * time.Millisecond):
	}
	message, _ := json.Marshal(inbound{T: "hello", Viewer: "viewer", CellW: 8, CellH: 16, PixelW: 1400, PixelH: 900})
	b.onMessage(nil, string(message), nil)
	select {
	case <-seeded:
	case <-time.After(time.Second):
		t.Fatal("ready listener never seeded")
	}
	b.onMessage(nil, string(message), nil)
	waitOutput(t, func() bool { return outputUsed(b) == 0 })
	// Synchronize with the loop before reading its captured event.
	read := make(chan struct{})
	b.commands <- func() {
		if string(prefix) != "first byte before first state" {
			t.Error("first output prefix was lost")
		}
		close(read)
	}
	<-read
}

// A real core pane closes its cancellation signal before PTY teardown; a sink
// waiting on GUI credit must not keep the child/pump alive after Close.
func TestOutputFlowCorePaneCloseCancelsBlockedSink(t *testing.T) {
	entered, returned := make(chan struct{}), make(chan struct{})
	var once bool
	sink := func(_ tiling.ID, _ uint64, _ []byte, done <-chan struct{}) {
		if !once {
			once = true
			close(entered)
		}
		<-done
		close(returned)
	}
	argv := []string{"/bin/sh", "-c", "echo output"}
	if runtime.GOOS == "windows" {
		argv = []string{"cmd.exe", "/c", "echo output"}
	}
	p, err := core.Spawn(core.SpawnOptions{ID: 1, Generation: 1, Spec: core.Spec{Label: "credit-test", Argv: argv}, Cols: 40, Rows: 10, Scrollback: 10, Notifier: core.NewNotifier(), Tee: sink})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("pane produced no output")
	}
	p.Close()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("pane close left sink waiting")
	}
}
