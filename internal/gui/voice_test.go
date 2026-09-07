package gui

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
	"github.com/Rias216/feather/internal/voice"
)

func TestVoiceAgentHelper(t *testing.T) {
	if os.Getenv("FEATHER_VOICE_AGENT_TEST") != "1" {
		return
	}
	fmt.Println("READY")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		fmt.Println("ACK:" + scanner.Text())
	}
	os.Exit(0)
}

func TestVoiceCreatesSessionLaunchesAgentAndSubmitsPrompt(t *testing.T) {
	t.Setenv("FEATHER_VOICE_AGENT_TEST", "1")
	argv := []string{os.Args[0], "-test.run=^TestVoiceAgentHelper$"}
	cfg := config.Defaults()
	cfg.Shell = argv
	cfg.Agents = append(cfg.Agents, config.Agent{Name: "recorder", Argv: argv})
	sessions := core.NewSessions(cfg, core.NewNotifier())
	defer sessions.Shutdown()
	sessions.Resize(tiling.Rect(0, 0, 160, 40))
	b := &bridge{sessions: sessions}
	plan := voice.Plan{Actions: []voice.Action{{Kind: "session_new", Text: "Voice integration"}, {Kind: "launch", Value: "recorder"}, {Kind: "prompt", Text: "voice integration"}}}
	if err := voice.Validate(plan, b.voiceContext()); err != nil {
		t.Fatal(err)
	}
	if err := b.executeVoice(plan); err != nil {
		t.Fatal(err)
	}
	s := sessions.Active()
	p := s.Focused()
	if len(sessions.All()) != 2 || s.Name != "Voice integration" || p.Spec.Label != "recorder" {
		t.Fatal("wrong session or agent")
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(p.Text(0, 0, 25, 100), "ACK:voice integration") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("agent did not receive submitted prompt: %s", p.Text(0, 0, 25, 100))
}

func voiceReply(t *testing.T, b *bridge) map[string]any {
	t.Helper()
	var result map[string]any
	b.emitEvent = func(name string, data any) {
		if name == "feather:voice" {
			r := data.(map[string]any)
			if r["type"] == "result" {
				result = r
			}
		}
	}
	select {
	case f := <-b.commands:
		f()
	case <-time.After(3 * time.Second):
		t.Fatal("voice command never completed")
	}
	if result == nil {
		t.Fatal("no voice result")
	}
	return result
}
func TestVoiceCommandRunsThroughSessionActions(t *testing.T) {
	b := benchmarkBridge(t)
	defer b.stopVoice()
	b.applyVoice(inbound{RequestID: "1", Do: "run", Text: "select window two"})
	r := voiceReply(t, b)
	if r["error"] != "" || b.session().Focus != 1002 {
		t.Fatalf("focus=%v result=%v", b.session().Focus, r)
	}
}
func TestVoiceRejectsChangedTargets(t *testing.T) {
	b := benchmarkBridge(t)
	defer b.stopVoice()
	b.applyVoice(inbound{RequestID: "1", Do: "run", Text: "select window two"})
	b.session().SetFocus(1003)
	r := voiceReply(t, b)
	if r["error"] == "" || b.session().Focus != 1003 {
		t.Fatalf("stale plan executed: %v", r)
	}
}
func TestVoiceCancelDiscardsLatePlan(t *testing.T) {
	b := benchmarkBridge(t)
	defer b.stopVoice()
	b.applyVoice(inbound{RequestID: "1", Do: "run", Text: "select window two"})
	b.applyVoice(inbound{RequestID: "2", Do: "cancel"})
	select {
	case f := <-b.commands:
		f()
	case <-time.After(3 * time.Second):
		t.Fatal("no completion")
	}
	if b.session().Focus != 1001 || b.voice.busy {
		t.Fatal("cancelled plan ran")
	}
}
func TestDictationPinsGeneration(t *testing.T) {
	b := benchmarkBridge(t)
	var result map[string]any
	b.emitEvent = func(_ string, v any) { result = v.(map[string]any) }
	b.applyVoice(inbound{RequestID: "1", Do: "dictate", ID: 1001, Owner: "1001:0", Text: "hello"})
	if result["error"] == "" || b.voice.busy {
		t.Fatal("accepted old pane generation")
	}
}
func TestVoiceContextIncludesPaneGenerationsAndMarks(t *testing.T) {
	b := benchmarkBridge(t)
	before := b.voiceContext()
	b.session().Pane(1001).Generation++
	if sameVoiceContext(before, b.voiceContext()) {
		t.Fatal("restart not detected")
	}
	before = b.voiceContext()
	b.session().Pane(1002).Marked = true
	if sameVoiceContext(before, b.voiceContext()) {
		t.Fatal("mark change not detected")
	}
}
func TestVoiceLayoutAndSidebar(t *testing.T) {
	b := benchmarkBridge(t)
	err := b.executeVoice(voice.Plan{Actions: []voice.Action{{Kind: "layout", Value: "grid"}, {Kind: "sidebar", Value: "hide"}}})
	if err != nil || b.session().Sidebar || b.session().LayoutHint == nil {
		t.Fatalf("%v", err)
	}
}
