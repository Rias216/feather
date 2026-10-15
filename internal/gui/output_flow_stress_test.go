package gui

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	encodinghex "encoding/hex"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// scripts/test-output-flow.cjs pairs this actual Go producer/credit bridge with
// the frontend's real bundled xterm parser. Keep the 52 MiB stress opt-in.
func TestOutputFlowStressHarness(t *testing.T) {
	if os.Getenv("FEATHER_OUTPUT_STRESS") != "1" {
		t.Skip("run node scripts/test-output-flow.cjs")
	}
	b := benchmarkBridge(t)
	b.started = make(chan struct{})
	defer b.stopOutput()
	encoder := json.NewEncoder(os.Stdout)
	write := func(value any) {
		if err := encoder.Encode(value); err != nil {
			t.Fatal(err)
		}
	}
	write(map[string]any{"kind": "ready"})
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			b.onMessage(nil, scanner.Text(), nil)
		}
	}()
	select {
	case <-b.started:
	case <-time.After(10 * time.Second):
		t.Fatal("parser readiness missing")
	}
	pattern := []byte("\x1b[1G\x1b[31mfeather café 日本語\x1b[0m ")
	chunk := bytes.Repeat(pattern, outputChunkLimit/len(pattern))
	chunk = append(chunk, bytes.Repeat([]byte(" "), outputChunkLimit-len(chunk))...)
	const total = 52 << 20
	const suffix = "\x18\x1bc\x1b[32mCOMPLETE\x1b[0m\r\n\x1b[?1049hALT SCREEN\x1b[?1049lEND\r\n"
	resize := make(chan chan struct{})
	produced := make(chan string, 1)
	go func() {
		hash := sha256.New()
		for offset := 0; offset < total; offset += len(chunk) {
			if offset == total/2 {
				resumed := make(chan struct{})
				resize <- resumed
				<-resumed
			}
			b.onPaneOutput(1001, 1, chunk, nil)
			_, _ = hash.Write(chunk)
		}
		b.onPaneOutput(1001, 1, []byte(suffix), nil)
		_, _ = hash.Write([]byte(suffix))
		produced <- encodinghex.EncodeToString(hash.Sum(nil))
	}()
	b.emitEvent = func(name string, value any) {
		if name == "feather:data" {
			write(map[string]any{"kind": "data", "data": value})
		}
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(120 * time.Second)
	defer deadline.Stop()
	var expectedHash string
	var peak uint64
	started := time.Now()
	for {
		b.outMu.Lock()
		used := b.output.used
		if used > peak {
			peak = used
		}
		b.outMu.Unlock()
		if used > outputPaneLimit {
			t.Fatal("single-pane quota exceeded")
		}
		if expectedHash != "" && used == 0 {
			write(map[string]any{"kind": "summary", "bytes": total + len(suffix), "sha256": expectedHash, "peakOutstanding": peak, "elapsedMs": time.Since(started).Milliseconds(), "paneLimit": outputPaneLimit, "globalLimit": outputTotalLimit})
			return
		}
		select {
		case <-ticker.C:
			b.flush(false)
		case resumed := <-resize:
			b.flush(false)
			write(map[string]any{"kind": "geometry", "cols": 40, "rows": 12})
			close(resumed)
		case expectedHash = <-produced:
			b.flush(false)
		case <-inputDone:
			t.Fatal("parser disconnected before completion")
		case <-deadline.C:
			t.Fatal("output pipeline stalled")
		}
	}
}
