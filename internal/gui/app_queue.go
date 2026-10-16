package gui

const appLaneCapacity = requestLaneCapacity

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

func runAppQueue(queue <-chan appJob, run, reject func(appJob)) {
	runKeyedQueue(queue, appLaneKey, run, reject)
}
