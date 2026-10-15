package gui

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/apphost"
)

func queuedAppJob(app, action, id string) appJob {
	return appJob{Manager: &apphost.Manager{ID: "manager"}, Message: inbound{
		Owner: "owner", RequestID: id, AppRequest: apphost.Request{App: app, Action: action},
	}}
}

func awaitAppQueue[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(5 * time.Second):
		t.Fatal("app queue did not make progress")
		var zero T
		return zero
	}
}

func TestAppQueueSerializesInputAndDrainsOnClose(t *testing.T) {
	queue := make(chan appJob)
	started := make(chan string, 8)
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAppQueue(queue, func(job appJob) {
			started <- job.Message.RequestID
			if job.Message.RequestID == "first" {
				<-release
			}
		}, func(job appJob) { t.Errorf("unexpected rejection: %s", job.Message.RequestID) })
	}()
	queue <- queuedAppJob("a", "type", "first")
	if got := awaitAppQueue(t, started); got != "first" {
		t.Fatal(got)
	}
	queue <- queuedAppJob("a", "key", "second")
	queue <- queuedAppJob("a", "pointer", "third")
	queue <- queuedAppJob("a", "frame", "frame")
	queue <- queuedAppJob("b", "type", "other-app")
	other := queuedAppJob("a", "type", "other-owner")
	other.Message.Owner = "other"
	queue <- other
	for want := map[string]bool{"frame": true, "other-app": true, "other-owner": true}; len(want) > 0; {
		got := awaitAppQueue(t, started)
		if !want[got] {
			t.Fatalf("input overlapped or route repeated: %s", got)
		}
		delete(want, got)
	}
	close(queue)
	select {
	case <-done:
		t.Fatal("queue returned before its active job finished")
	default:
	}
	close(release)
	for _, want := range []string{"second", "third"} {
		if got := awaitAppQueue(t, started); got != want {
			t.Fatalf("started %s, want %s", got, want)
		}
	}
	awaitAppQueue(t, done)
}

func TestAppQueueOverloadPreservesCorrelationAndOtherRoutes(t *testing.T) {
	queue := make(chan appJob)
	started := make(chan string, appLaneCapacity+2)
	rejected := make(chan appJob, 1)
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAppQueue(queue, func(job appJob) {
			started <- job.Message.RequestID
			if job.Message.RequestID == "first" {
				<-release
			}
		}, func(job appJob) { rejected <- job })
	}()
	queue <- queuedAppJob("a", "type", "first")
	awaitAppQueue(t, started)
	for i := range appLaneCapacity {
		queue <- queuedAppJob("a", "type", fmt.Sprint(i))
	}
	overflow := queuedAppJob("a", "key", "overflow")
	overflow.Message.Session = "session"
	queue <- overflow
	job := awaitAppQueue(t, rejected)
	reply := appReply(job.Message, nil, "app action queue is full")
	if reply["requestId"] != "overflow" || reply["session"] != "session" || reply["owner"] != "owner" || reply["app"] != "a" || reply["action"] != "key" || reply["error"] != "app action queue is full" {
		t.Fatalf("overload correlation: %+v", reply)
	}
	queue <- queuedAppJob("b", "type", "other")
	if got := awaitAppQueue(t, started); got != "other" {
		t.Fatalf("full input lane blocked another app: %s", got)
	}
	close(queue)
	close(release)
	for i := range appLaneCapacity {
		if got := awaitAppQueue(t, started); got != fmt.Sprint(i) {
			t.Fatalf("queued input = %s, want %d", got, i)
		}
	}
	awaitAppQueue(t, done)
}

func TestAppQueueTransientRoutesReleaseWorkersAndManagers(t *testing.T) {
	baseline := runtime.NumGoroutine()
	queue := make(chan appJob)
	finished := make(chan struct{}, 4096)
	collected := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runAppQueue(queue, func(appJob) { finished <- struct{}{} }, func(job appJob) {
			t.Errorf("transient route rejected: %s", job.Message.RequestID)
		})
	}()
	// The helper keeps the manager pointer out of this test's stack while GC
	// verifies that an idle route no longer roots its manager.
	func() {
		job := queuedAppJob("collect", "frame", "collect")
		runtime.SetFinalizer(job.Manager, func(*apphost.Manager) { collected <- struct{}{} })
		queue <- job
	}()
	for i := range 3000 {
		queue <- queuedAppJob(fmt.Sprint(i), "frame", "transient")
	}
	for range 3001 {
		awaitAppQueue(t, finished)
	}
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > baseline+2 && time.Now().Before(deadline) {
		runtime.Gosched()
	}
	if retained := runtime.NumGoroutine() - baseline; retained > 2 {
		t.Errorf("3001 completed routes retained %d goroutines", retained)
	}
	for attempts := 0; attempts < 10 && len(collected) == 0; attempts++ {
		runtime.GC()
		runtime.Gosched()
	}
	awaitAppQueue(t, collected)
	// Reusing a retired route must work, including a close racing completion.
	queue <- queuedAppJob("collect", "frame", "again")
	close(queue)
	awaitAppQueue(t, finished)
	awaitAppQueue(t, done)
}
