package apphost

import (
	"context"
	"strings"
	"testing"
)

func TestAppConnectionsCannotProvisionChildSessions(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("lab-agent", "agent")
	_, err := m.Do(context.Background(), "lab-agent", Request{Action: "session-enable"})
	if err == nil || !strings.Contains(err.Error(), "unavailable through an app connection") {
		t.Fatalf("unexpected provisioning response: %v", err)
	}
}

func TestCLISelectAcceptsAppFlag(t *testing.T) {
	m := NewManager()
	defer m.Close()
	env := m.Register("cli-select", "agent")
	t.Setenv("FEATHER_APP_URL", env["FEATHER_APP_URL"])
	t.Setenv("FEATHER_APP_TOKEN", env["FEATHER_APP_TOKEN"])
	o := m.owners["cli-select"]
	o.instances["a1"] = &instanceInternal{Instance: Instance{ID: "a1", Owner: "cli-select"}}
	o.order = []string{"a1"}
	if err := CLI([]string{"--app", "a1", "select"}); err != nil {
		t.Fatal(err)
	}
	if o.active != "a1" {
		t.Fatal("select didn't preserve explicit app target")
	}
}
