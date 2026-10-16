package gui

import (
	"context"
	"time"
)

type browserFrameRequest struct {
	ctx    context.Context
	cancel context.CancelFunc
	owner  string
	tab    string
}

func browserFrameKey(msg inbound) string { return msg.Session + "/" + msg.RequestID }

func (b *bridge) queueBrowser(msg inbound) {
	job := browserJob{Message: msg, Manager: b.session().Browser, Deadline: time.Now().Add(4 * time.Second)}
	if msg.Request.Action == "frame" {
		ctx, cancel := context.WithDeadline(context.Background(), job.Deadline)
		job.frame = &browserFrameRequest{ctx: ctx, cancel: cancel, owner: msg.Owner, tab: msg.Request.Tab}
		b.browserMu.Lock()
		if b.browserFrames == nil {
			b.browserFrames = make(map[string]*browserFrameRequest)
		}
		key := browserFrameKey(msg)
		if b.browserFrames[key] != nil {
			b.browserMu.Unlock()
			cancel()
			b.emit("feather:browser", browserReply(msg, nil, "browser frame request is already pending"))
			return
		}
		b.browserFrames[key] = job.frame
		b.browserMu.Unlock()
	}
	select {
	case b.browserQueue <- job:
	default:
		b.finishBrowserFrame(job)
		b.emit("feather:browser", browserReply(msg, nil, "browser queue is full"))
	}
}

// Cancel only the exact preview request. The active session may already have
// changed; its original owner, tab and session still identify the old frame.
func (b *bridge) cancelBrowserFrame(msg inbound) {
	b.browserMu.Lock()
	pending := b.browserFrames[browserFrameKey(msg)]
	b.browserMu.Unlock()
	if pending != nil && pending.owner == msg.Owner && pending.tab == msg.Request.Tab {
		pending.cancel()
	}
}

func (b *bridge) finishBrowserFrame(job browserJob) {
	if job.frame == nil {
		return
	}
	b.browserMu.Lock()
	key := browserFrameKey(job.Message)
	if b.browserFrames[key] == job.frame {
		delete(b.browserFrames, key)
	}
	b.browserMu.Unlock()
	job.frame.cancel()
}

// Every tab of an owner shares a FIFO, matching the browser manager's lock.
// A slow navigation or capture for one owner cannot block another owner.
func runBrowserQueue(queue <-chan browserJob, run, reject func(browserJob)) {
	runKeyedQueue(queue, func(job browserJob) string {
		return job.Manager.ID + "/" + job.Message.Owner
	}, run, reject)
}
