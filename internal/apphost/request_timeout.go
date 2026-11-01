package apphost

import "time"

func launchTimeout(req Request) time.Duration {
	if req.TimeoutMs > 0 {
		return boundedRequestDuration(req.TimeoutMs)
	}
	if req.Package != "" || isChromiumApp(req.Path) {
		return 60 * time.Second // package copying and cold antivirus scans
	}
	return 15 * time.Second
}

func boundedRequestDuration(milliseconds int) time.Duration {
	if milliseconds > 120000 {
		milliseconds = 120000
	}
	return time.Duration(milliseconds) * time.Millisecond
}

// The client and HTTP handler must agree on the operation's budget. Keep a
// small outer margin so a timed-out launch can still return its diagnostic.
func appRequestTimeout(req Request) time.Duration {
	switch req.Action {
	case "launch", "desktop":
		return launchTimeout(req) + time.Second
	case "wait":
		if req.TimeoutMs > 0 {
			return boundedRequestDuration(req.TimeoutMs) + time.Second
		}
	case "flow", "resume":
		return 120 * time.Second
	}
	return 30 * time.Second
}
