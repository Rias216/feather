package gui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/core"
)

func queuedBrowserJob(manager, owner, tab, action, id string) browserJob {
	return browserJob{Manager: &browse.Manager{ID: manager}, Message: inbound{
		Session: manager, Owner: owner, RequestID: id, Request: browse.Request{Tab: tab, Action: action},
	}}
}

func TestBrowserQueueIsolatesOwnersAndPreservesEachOwnersOrder(t *testing.T) {
	queue := make(chan browserJob)
	started := make(chan string, 8)
	release, done := make(chan struct{}), make(chan struct{})
	closeQueue := sync.OnceFunc(func() { close(queue) })
	releaseSlow := sync.OnceFunc(func() { close(release) })
	defer closeQueue()
	defer releaseSlow()
	go func() {
		defer close(done)
		runBrowserQueue(queue, func(job browserJob) {
			started <- job.Message.RequestID
			if job.Message.RequestID == "slow-frame" {
				<-release
			}
		}, func(job browserJob) { t.Errorf("unexpected rejection: %s", job.Message.RequestID) })
	}()
	queue <- queuedBrowserJob("b1", "one", "t1", "frame", "slow-frame")
	if got := awaitAppQueue(t, started); got != "slow-frame" {
		t.Fatal(got)
	}
	// Different tabs of one owner still share the manager's FIFO.
	queue <- queuedBrowserJob("b1", "one", "t2", "text", "second")
	queue <- queuedBrowserJob("b1", "one", "t1", "pointer", "third")
	queue <- queuedBrowserJob("b1", "two", "t3", "text", "other-owner")
	queue <- queuedBrowserJob("b2", "one", "t1", "text", "other-session")
	for want := map[string]bool{"other-owner": true, "other-session": true}; len(want) > 0; {
		got := awaitAppQueue(t, started)
		if !want[got] {
			t.Fatalf("same-owner requests overlapped or a route repeated: %s", got)
		}
		delete(want, got)
	}
	closeQueue()
	select {
	case <-done:
		t.Fatal("dispatcher did not drain its running work")
	default:
	}
	releaseSlow()
	for _, want := range []string{"second", "third"} {
		if got := awaitAppQueue(t, started); got != want {
			t.Fatalf("started %s, want %s", got, want)
		}
	}
	awaitAppQueue(t, done)
}

func TestBrowserQueueOverloadKeepsCorrelationAndOtherOwnersResponsive(t *testing.T) {
	queue := make(chan browserJob)
	started := make(chan string, requestLaneCapacity+2)
	rejected := make(chan browserJob, 1)
	release, done := make(chan struct{}), make(chan struct{})
	closeQueue := sync.OnceFunc(func() { close(queue) })
	releaseSlow := sync.OnceFunc(func() { close(release) })
	defer closeQueue()
	defer releaseSlow()
	go func() {
		defer close(done)
		runBrowserQueue(queue, func(job browserJob) {
			started <- job.Message.RequestID
			if job.Message.RequestID == "first" {
				<-release
			}
		}, func(job browserJob) { rejected <- job })
	}()
	queue <- queuedBrowserJob("b1", "one", "t1", "frame", "first")
	awaitAppQueue(t, started)
	for i := range requestLaneCapacity {
		queue <- queuedBrowserJob("b1", "one", "t2", "text", fmt.Sprint(i))
	}
	queue <- queuedBrowserJob("b1", "one", "t2", "key", "overflow")
	job := awaitAppQueue(t, rejected)
	reply := browserReply(job.Message, nil, "browser action queue is full")
	if reply["session"] != "b1" || reply["owner"] != "one" || reply["tab"] != "t2" || reply["requestId"] != "overflow" || reply["action"] != "key" || reply["error"] != "browser action queue is full" {
		t.Fatalf("overload correlation: %+v", reply)
	}
	queue <- queuedBrowserJob("b1", "two", "t3", "text", "other-owner")
	if got := awaitAppQueue(t, started); got != "other-owner" {
		t.Fatalf("a full lane blocked another owner: %s", got)
	}
	closeQueue()
	releaseSlow()
	for i := range requestLaneCapacity {
		if got := awaitAppQueue(t, started); got != fmt.Sprint(i) {
			t.Fatalf("queued input = %s, want %d", got, i)
		}
	}
	awaitAppQueue(t, done)
}

func TestExpiredBrowserInputIsNotDelivered(t *testing.T) {
	m := browse.NewManager()
	defer m.Close()
	m.Register("one", "one")
	var replies []map[string]any
	b := &bridge{notifier: core.NewNotifier(), emitEvent: func(_ string, data any) {
		replies = append(replies, data.(map[string]any))
	}}
	job := queuedBrowserJob(m.ID, "one", "", "text", "expired")
	job.Manager = m
	job.Deadline = time.Now().Add(-time.Second)
	b.runBrowserJob(job)
	if len(replies) != 1 || replies[0]["requestId"] != "expired" || !strings.Contains(replies[0]["error"].(string), "deadline exceeded") {
		t.Fatalf("expired input replies = %+v", replies)
	}
	if len(m.Tabs()) != 0 {
		t.Fatal("expired input created a browser instance")
	}
}

func TestBrowserPreviewCancellationKeepsItsOriginalIdentityAndReleasesState(t *testing.T) {
	b := benchmarkBridge(t)
	b.browserQueue = make(chan browserJob, 2)
	first := b.session()
	first.Browser.Register("one", "one")
	var replies []map[string]any
	b.emitEvent = func(_ string, data any) { replies = append(replies, data.(map[string]any)) }
	message := inbound{T: "browserAction", Session: first.Browser.ID, Owner: "one", RequestID: "preview", Request: browse.Request{Action: "frame", Tab: "t1"}}
	b.apply(message)
	job := <-b.browserQueue
	if job.frame == nil || job.frame.ctx.Err() != nil {
		t.Fatal("preview did not acquire a live cancellable context")
	}
	b.apply(message)
	if len(b.browserQueue) != 0 || len(replies) != 1 || replies[0]["error"] != "browser frame request is already pending" || job.frame.ctx.Err() != nil {
		t.Fatal("duplicate preview replaced or cancelled the original")
	}
	input := message
	input.RequestID, input.Request.Action = "input", "text"
	b.apply(input)
	if (<-b.browserQueue).frame != nil {
		t.Fatal("input was registered as a cancellable preview")
	}
	cancellation := message
	cancellation.T = "browserCancel"
	for _, wrong := range []inbound{
		{T: "browserCancel", Session: message.Session, Owner: "wrong", RequestID: message.RequestID, Request: message.Request},
		{T: "browserCancel", Session: message.Session, Owner: message.Owner, RequestID: message.RequestID, Request: browse.Request{Tab: "wrong"}},
		{T: "browserCancel", Session: "wrong", Owner: message.Owner, RequestID: message.RequestID, Request: message.Request},
		{T: "browserCancel", Session: message.Session, Owner: message.Owner, RequestID: "input", Request: message.Request},
	} {
		b.apply(wrong)
		if job.frame.ctx.Err() != nil {
			t.Fatal("an unrelated cancellation reached the preview")
		}
	}
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	b.sessions.New()
	b.apply(cancellation)
	if !errors.Is(job.frame.ctx.Err(), context.Canceled) {
		t.Fatal("changing sessions prevented cancellation of its old preview")
	}
	b.runBrowserJob(job)
	b.browserMu.Lock()
	remaining := len(b.browserFrames)
	b.browserMu.Unlock()
	if remaining != 0 {
		t.Fatal("completed preview retained cancellation state")
	}
	if reply := replies[len(replies)-1]; reply["session"] != message.Session || reply["requestId"] != message.RequestID || reply["owner"] != message.Owner {
		t.Fatalf("cancelled reply lost its original identity: %+v", reply)
	}
}
