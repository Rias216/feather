package apphost

import (
	"testing"
	"time"
)

func TestLaunchTransportBudgetIncludesPackageStaging(t *testing.T) {
	for _, req := range []Request{
		{Action: "launch", Package: "application"},
		{Action: "launch", TimeoutMs: 60000},
	} {
		if launchTimeout(req) != 60*time.Second || appRequestTimeout(req) <= launchTimeout(req) {
			t.Fatal("launch budget would be cut off by the transport", req, launchTimeout(req), appRequestTimeout(req))
		}
	}
	if launchTimeout(Request{Action: "launch"}) != 15*time.Second {
		t.Fatal("standalone launch default changed")
	}
	if appRequestTimeout(Request{Action: "launch", TimeoutMs: int(^uint(0) >> 1)}) != 121*time.Second {
		t.Fatal("deadline overflowed its bound")
	}
}
