//go:build windows

package apphost

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Drain application stdout/stderr without retaining an unbounded log or
// blocking its writers. Only this owner's failed launch returns the tail.
type appStartupTrace struct {
	reader       *os.File
	done, exited chan struct{}
	exitCode     atomic.Uint32
	mu           sync.Mutex
	tail         []byte
	commands     chan []byte // only the desktop shell has a command transport
	partial      []byte
}

const appStartupTailLimit = 16 << 10

func (t *appStartupTrace) Write(data []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(data)
	if t.commands != nil {
		t.partial = append(t.partial, data...)
		for {
			end := bytes.IndexByte(t.partial, '\n')
			if end < 0 {
				break
			}
			line := t.partial[:end]
			if bytes.HasPrefix(line, []byte("@feather-shell:")) && len(line) <= 64<<10 {
				command := bytes.TrimSpace(line[len("@feather-shell:"):])
				select {
				case t.commands <- bytes.Clone(command):
				default: // the UI permits one pending request; never block app output
				}
			}
			t.partial = t.partial[end+1:]
		}
		if len(t.partial) > 64<<10 {
			t.partial = nil
		}
	}
	if n >= appStartupTailLimit {
		t.tail = append(t.tail[:0], data[n-appStartupTailLimit:]...)
	} else {
		if remove := len(t.tail) + n - appStartupTailLimit; remove > 0 {
			copy(t.tail, t.tail[remove:])
			t.tail = t.tail[:len(t.tail)-remove]
		}
		t.tail = append(t.tail, data...)
	}
	return n, nil
}

func newAppStartupTrace(shell bool) (*appStartupTrace, *os.File, windows.Handle, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, nil, 0, err
	}
	if err := windows.SetHandleInformation(windows.Handle(writer.Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		reader.Close()
		writer.Close()
		return nil, nil, 0, err
	}
	security := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
	name, _ := windows.UTF16PtrFromString("NUL")
	input, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, &security, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		reader.Close()
		writer.Close()
		return nil, nil, 0, err
	}
	trace := &appStartupTrace{reader: reader, done: make(chan struct{}), exited: make(chan struct{})}
	if shell {
		trace.commands = make(chan []byte, 8)
	}
	go func() { _, _ = io.Copy(trace, reader); close(trace.done) }()
	return trace, writer, input, nil
}

func (t *appStartupTrace) watch(process windows.Handle) {
	go func() {
		_, _ = windows.WaitForSingleObject(process, windows.INFINITE)
		var code uint32
		_ = windows.GetExitCodeProcess(process, &code)
		t.exitCode.Store(code)
		close(t.exited)
		windows.CloseHandle(process)
	}()
}

func (d *privateDesktop) startupDetails(ctx context.Context) string {
	if d == nil || d.trace == nil {
		return ""
	}
	trace := d.trace
	select {
	case <-trace.exited:
	case <-ctx.Done():
	}
	// Called after the job became empty, so all inherited write handles close.
	select {
	case <-trace.done:
	case <-ctx.Done():
	}
	trace.mu.Lock()
	text := strings.TrimSpace(string(trace.tail))
	trace.mu.Unlock()
	result := fmt.Sprintf("; process exit code 0x%08X", trace.exitCode.Load())
	if text != "" {
		result += "; startup output: " + text
	}
	return result
}

// Read the captured tail without waiting for process exit or calling UIA.
// A stalled application must remain diagnosable through its owner's connection.
func (d *privateDesktop) startupSnapshot() map[string]any {
	result := map[string]any{"output": "", "launcherExited": false, "processesRunning": false}
	if d == nil {
		return result
	}
	d.accessMu.Lock()
	if !d.closed {
		result["processesRunning"] = d.hasProcesses()
	}
	d.accessMu.Unlock()
	if trace := d.trace; trace != nil {
		trace.mu.Lock()
		result["output"] = strings.TrimSpace(string(trace.tail))
		trace.mu.Unlock()
		select {
		case <-trace.exited:
			result["launcherExited"] = true
			result["exitCode"] = fmt.Sprintf("0x%08X", trace.exitCode.Load())
		default:
		}
	}
	return result
}
