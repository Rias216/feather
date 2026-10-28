package gui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Rias216/feather/internal/core"
)

func testVoiceAccess(b *bridge) *voiceAccess {
	access := &voiceAccess{epoch: b.voice.planEpoch}
	b.rememberVoiceAccess(access)
	return access
}

func TestVoiceToolsUseWorkspaceActionsAndRejectStaleTargets(t *testing.T) {
	b := benchmarkBridge(t)
	access := testVoiceAccess(b)
	call := func(name, args string) controlResult {
		return b.prepareVoiceControl(context.Background(), access, name, json.RawMessage(args))
	}
	if reply := call("feather_actions", `{"actions":[{"kind":"focus","pane":1002},{"kind":"sidebar","value":"app"}]}`); reply.err != nil {
		t.Fatal(reply.err)
	}
	if b.session().Focus != 1002 || b.session().SideTab != core.SideApp || !access.mutated {
		t.Fatal("Feather tool did not use normal workspace controls")
	}
	b.session().Pane(1002).Generation++
	if reply := call("feather_actions", `{"actions":[{"kind":"focus","pane":1003}]}`); reply.err == nil {
		t.Fatal("stale pane generation accepted")
	}
	if reply := call("feather_state", `{}`); reply.err != nil {
		t.Fatal(reply.err)
	}
	if reply := call("feather_actions", `{"actions":[{"kind":"focus","pane":1003}]}`); reply.err != nil {
		t.Fatal(reply.err)
	}
	if b.session().Focus != 1003 {
		t.Fatal("fresh workspace was not usable")
	}
}

func TestVoiceToolCancellationAndFullPlanValidation(t *testing.T) {
	b := benchmarkBridge(t)
	access := testVoiceAccess(b)
	bad := json.RawMessage(`{"actions":[{"kind":"focus","pane":1002},{"kind":"focus","pane":9000}]}`)
	if reply := b.prepareVoiceControl(context.Background(), access, "feather_actions", bad); reply.err == nil || b.session().Focus != 1001 {
		t.Fatal("partially executed invalid plan")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if reply := b.prepareVoiceControl(ctx, access, "feather_actions", json.RawMessage(`{"actions":[{"kind":"focus","pane":1002}]}`)); reply.err == nil || b.session().Focus != 1001 {
		t.Fatal("cancelled tool executed")
	}
	b.voice.planEpoch++
	if reply := b.prepareVoiceControl(context.Background(), access, "feather_state", json.RawMessage(`{}`)); reply.err == nil {
		t.Fatal("obsolete controller could still access window")
	}
}

func TestVoiceToolsReuseBrowserAndAppGuidesAndManagers(t *testing.T) {
	b := benchmarkBridge(t)
	access := testVoiceAccess(b)
	for _, topic := range []string{"browser", "app", "ui"} {
		reply := b.prepareVoiceControl(context.Background(), access, "feather_help", json.RawMessage(`{"topic":"`+topic+`"}`))
		if reply.err != nil || reply.value == "" {
			t.Fatalf("missing existing %s guide: %v", topic, reply.err)
		}
	}
	for _, name := range []string{"feather_browser", "feather_app"} {
		reply := b.prepareVoiceControl(context.Background(), access, name, json.RawMessage(`{"request":{"action":"list"}}`))
		if reply.err != nil || reply.work == nil {
			t.Fatalf("%s: %v", name, reply.err)
		}
		if _, err := reply.work(context.Background()); err != nil {
			t.Fatalf("existing manager did not accept %s: %v", name, err)
		}
	}
	if len(b.voice.controlOwners) != 1 {
		t.Fatal("controller registered duplicate owners")
	}
}

func TestVoiceUIAndRepositoryToolsKeepExistingGuards(t *testing.T) {
	b := benchmarkBridge(t)
	access := testVoiceAccess(b)
	for _, args := range []string{`{"message":{"t":"voice","do":"configure"}}`, `{"message":{"t":"confirm","confirmationId":"old","confirm":true}}`, `{"message":{"t":"tile","id":9999,"do":"close"}}`} {
		if reply := b.prepareVoiceControl(context.Background(), access, "feather_ui", json.RawMessage(args)); reply.err == nil {
			t.Fatalf("invalid UI request accepted: %s", args)
		}
	}
	if reply := b.prepareVoiceControl(context.Background(), access, "feather_git", json.RawMessage(`{"request":{"action":"stage"}}`)); reply.err == nil || !strings.Contains(reply.err.Error(), "expectedBranch") {
		t.Fatal("git mutation bypassed the UI's branch guard")
	}
}
