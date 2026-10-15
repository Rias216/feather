package gui

const appLaneCapacity = 64

func appLaneKey(job appJob) string {
	key := job.Manager.ID + "/" + job.Message.Owner + "/" + job.Message.AppRequest.App
	switch job.Message.AppRequest.Action {
	case "frame", "screenshot":
		key += "/frames"
	case "resize", "pointer", "type", "key", "click", "move", "scroll", "focus":
		key += "/input"
	case "exec":
		key += "/exec"
	}
	return key
}

// Only the dispatcher owns the queues. Workers return a key after completing a
// job, allowing an empty lane to disappear immediately without racing an enqueue.
// Idle apps and closed sessions retain neither workers nor channel buffers.
func runAppQueue(queue <-chan appJob, run, reject func(appJob)) {
	lanes := make(map[string][]appJob)
	completed := make(chan string)
	start := func(key string, job appJob) {
		go func() {
			run(job)
			completed <- key
		}()
	}
	for queue != nil || len(lanes) > 0 {
		select {
		case job, ok := <-queue:
			if !ok {
				queue = nil
				continue
			}
			key := appLaneKey(job)
			pending, active := lanes[key]
			if !active {
				lanes[key] = nil
				start(key, job)
			} else if len(pending) < appLaneCapacity {
				lanes[key] = append(pending, job)
			} else {
				reject(job)
			}
		case key := <-completed:
			pending := lanes[key]
			if len(pending) == 0 {
				delete(lanes, key)
				continue
			}
			job := pending[0]
			pending[0] = appJob{}
			lanes[key] = pending[1:]
			start(key, job)
		}
	}
}
