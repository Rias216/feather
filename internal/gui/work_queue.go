package gui

const requestLaneCapacity = 64

// The dispatcher owns each FIFO. A lane exists only while it has running or
// queued work, so transient routes retain neither workers nor request buffers.
func runKeyedQueue[T any](queue <-chan T, route func(T) string, run, reject func(T)) {
	lanes := make(map[string][]T)
	completed := make(chan string)
	start := func(key string, job T) {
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
			key := route(job)
			pending, active := lanes[key]
			if !active {
				lanes[key] = nil
				start(key, job)
			} else if len(pending) < requestLaneCapacity {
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
			var zero T
			pending[0] = zero
			lanes[key] = pending[1:]
			start(key, job)
		}
	}
}
