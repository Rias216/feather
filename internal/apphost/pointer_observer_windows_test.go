//go:build windows

package apphost

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Observe, never intercept, physical input. Live tests also run while a person
// uses the computer; cursor position and GetLastInputInfo alone cannot identify
// overlapping physical movement (several events can share the same tick).
type pointerObserver struct {
	physical, injected atomic.Uint64
	thread             uint32
	flushed            chan struct{}
}

func (observer *pointerObserver) flush(t *testing.T) {
	t.Helper()
	if ok, _, err := modUser32.NewProc("PostThreadMessageW").Call(uintptr(observer.thread), 0x8001, 0, 0); ok == 0 {
		t.Fatal("flush physical pointer observation", err)
	}
	select {
	case <-observer.flushed:
	case <-time.After(time.Second):
		t.Fatal("pointer observer did not respond")
	}
}

func (observer *pointerObserver) awaitInput(t *testing.T, physical, injected uint64) {
	t.Helper()
	// Windows can publish the physical cursor position before dispatching its
	// low-level input notification. Drain that notification before attributing
	// a concurrent cursor change to an App Lab request.
	deadline := time.Now().Add(100 * time.Millisecond)
	for observer.physical.Load() == physical && observer.injected.Load() == injected && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		observer.flush(t)
	}
}

func observeSystemPointer(t *testing.T) *pointerObserver {
	t.Helper()
	observer := &pointerObserver{flushed: make(chan struct{}, 1)}
	ready := make(chan error, 1)
	done := make(chan struct{})
	var threadID uint32
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		tid, _, _ := modKernel32.NewProc("GetCurrentThreadId").Call()
		threadID = uint32(tid)
		observer.thread = threadID
		next := modUser32.NewProc("CallNextHookEx")
		callback := syscall.NewCallback(func(code int32, message, info uintptr) uintptr {
			if code >= 0 {
				var event struct {
					Point             point
					Data, Flags, Time uint32
					Extra             uintptr
				}
				event = *(*struct {
					Point             point
					Data, Flags, Time uint32
					Extra             uintptr
				})(unsafe.Pointer(info))
				if event.Flags&1 == 0 {
					observer.physical.Add(1)
				} else {
					observer.injected.Add(1)
				}
			}
			result, _, _ := next.Call(0, uintptr(code), message, info)
			return result
		})
		module, _, _ := modKernel32.NewProc("GetModuleHandleW").Call(0)
		hook, _, err := modUser32.NewProc("SetWindowsHookExW").Call(14, callback, module, 0)
		if hook == 0 {
			ready <- err
			return
		}
		defer modUser32.NewProc("UnhookWindowsHookEx").Call(hook)
		ready <- nil
		var message struct {
			Window  uintptr
			Message uint32
			W, L    uintptr
			Time    uint32
			Point   point
			Private uint32
		}
		get := modUser32.NewProc("GetMessageW")
		for {
			result, _, _ := get.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
			if int32(result) <= 0 {
				return
			}
			if message.Message == 0x8001 {
				observer.flushed <- struct{}{}
			}
		}
	}()
	if err := <-ready; err != nil {
		t.Fatal("observe physical pointer:", err)
	}
	t.Cleanup(func() { modUser32.NewProc("PostThreadMessageW").Call(uintptr(threadID), 0x12, 0, 0); <-done })
	return observer
}
