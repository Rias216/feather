package gui

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/control"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
	"github.com/Rias216/feather/internal/voice"
)

func TestVoiceWorkflowRuntime(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is unavailable")
	}
	out, err := exec.Command(node, filepath.Join("testdata", "voice_workflow_runtime.cjs")).CombinedOutput()
	if err != nil {
		t.Fatalf("voice workflow: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}

func TestVoiceSelectionRuntime(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is unavailable")
	}
	out, err := exec.Command(node, filepath.Join("testdata", "voice_selection_runtime.cjs")).CombinedOutput()
	if err != nil {
		t.Fatalf("voice selection: %v\n%s", err, out)
	}
	t.Logf("%s", out)
}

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

func TestVoicePlannerHelper(t *testing.T) {
	if os.Getenv("FEATHER_VOICE_PLANNER_TEST") != "1" {
		return
	}
	if os.Getenv("FEATHER_VOICE_PLANNER_TOOLS") == "1" {
		var reply struct {
			Error string `json:"error"`
		}
		err := control.Request(context.Background(), "POST", "/call", control.Call{Name: "feather_actions", Arguments: []byte(`{"actions":[{"kind":"focus","pane":1002},{"kind":"sidebar","value":"app"}]}`)}, &reply)
		if err != nil || reply.Error != "" {
			fmt.Fprintln(os.Stderr, err, reply.Error)
			os.Exit(4)
		}
		if os.Getenv("FEATHER_VOICE_PLANNER_REPEAT") != "1" {
			fmt.Print(`{"actions":[]}`)
			os.Exit(0)
		}
	}
	fmt.Print(`{"actions":[{"kind":"focus","pane":1002}]}`)
	os.Exit(0)
}

func TestVoiceControllerCanUseFeatherToolsWithoutRepeatingFinalActions(t *testing.T) {
	for _, repeat := range []string{"0", "1"} {
		t.Run("repeat="+repeat, func(t *testing.T) {
			b := benchmarkBridge(t)
			useVoicePlanner(t, b)
			defer b.stopVoice()
			t.Setenv("FEATHER_VOICE_PLANNER_TOOLS", "1")
			t.Setenv("FEATHER_VOICE_PLANNER_REPEAT", repeat)
			var result map[string]any
			b.emitEvent = func(name string, value any) {
				if name == "feather:voice" {
					reply := value.(map[string]any)
					if reply["type"] == "result" {
						result = reply
					}
				}
			}
			b.applyVoice(inbound{RequestID: "tools", Do: "run", Text: "select terminal two and open App Lab"})
			timeout := time.After(8 * time.Second)
			for result == nil {
				select {
				case command := <-b.commands:
					command()
				case <-timeout:
					t.Fatal("tool-backed controller did not complete")
				}
			}
			if b.session().Focus != 1002 || b.session().SideTab != core.SideApp {
				t.Fatal("controller's tool action did not reach Feather")
			}
			if repeat == "0" && result["error"] != "" {
				t.Fatalf("tool result was rejected: %v", result)
			}
			if repeat == "1" && !strings.Contains(result["error"].(string), "refusing to repeat") {
				t.Fatalf("duplicate final actions accepted: %v", result)
			}
		})
	}
}

func useVoicePlanner(t *testing.T, b *bridge) {
	t.Helper()
	t.Setenv("FEATHER_VOICE_PLANNER_TEST", "1")
	b.session().Cfg.Voice = config.Voice{Harness: "custom", Controller: config.Cmd{os.Args[0], "-test.run=^TestVoicePlannerHelper$"}}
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
	useVoicePlanner(t, b)
	defer b.stopVoice()
	b.applyVoice(inbound{RequestID: "1", Do: "run", Text: "select window two"})
	r := voiceReply(t, b)
	if r["error"] != "" || b.session().Focus != 1002 {
		t.Fatalf("focus=%v result=%v", b.session().Focus, r)
	}
}
func TestVoiceRejectsChangedTargets(t *testing.T) {
	b := benchmarkBridge(t)
	useVoicePlanner(t, b)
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
	useVoicePlanner(t, b)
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

func TestVoiceControllerSettingsAreWindowOwnedAndApplyWithoutRestart(t *testing.T) {
	t.Setenv("FEATHER_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	b := benchmarkBridge(t)
	before := len(b.session().Panes)
	speech, stopSpeech := context.WithCancel(context.Background())
	plan, stopPlan := context.WithCancel(context.Background())
	defer stopSpeech()
	defer stopPlan()
	b.voice.speechCancel, b.voice.planCancel, b.voice.busy = stopSpeech, stopPlan, true
	var result map[string]any
	b.emitEvent = func(_ string, data any) { result = data.(map[string]any) }
	cfg := config.Voice{Harness: "custom", Controller: config.Cmd{"voice-controller", "{model}"}, Model: "voice-model"}
	b.applyVoice(inbound{RequestID: "settings", Do: "configure", VoiceSettings: &cfg})
	if result["type"] != "configured" || result["error"] != "" || speech.Err() == nil || plan.Err() == nil || b.voice.busy {
		t.Fatalf("providers were not saved and cancelled: %v", result)
	}
	if b.session().Cfg.Voice.Model != cfg.Model || len(b.session().Panes) != before {
		t.Fatal("configuring the controller used a terminal or did not apply immediately")
	}
	newSession := b.sessions.New()
	if newSession.Cfg.Voice.Model != cfg.Model {
		t.Fatal("controller did not follow newly created sessions")
	}
	b.sessions.Close(b.sessions.Index())
	if b.session().Cfg.Voice.Model != cfg.Model {
		t.Fatal("closing a session discarded the controller")
	}
	loaded, warning := config.Load()
	if warning != "" || loaded.Voice.Model != "voice-model" {
		t.Fatalf("settings did not survive reload: %s", warning)
	}
}

func TestVoiceConfigureKeepsModelListingAlive(t *testing.T) {
	t.Setenv("FEATHER_CONFIG", filepath.Join(t.TempDir(), "config.toml"))
	b := benchmarkBridge(t)
	catalog, stopCatalog := context.WithCancel(context.Background())
	defer stopCatalog()
	b.voice.modelsCancel = stopCatalog
	cfg := config.Voice{Harness: "opencode"}
	b.applyVoice(inbound{RequestID: "settings", Do: "configure", VoiceSettings: &cfg})
	if catalog.Err() != nil {
		t.Fatal("saving a controller cancelled an independent model listing")
	}
	b.stopVoice()
	if catalog.Err() == nil {
		t.Fatal("closing the window did not cancel the model listing")
	}
}
func TestVoiceLayoutAndSidebar(t *testing.T) {
	b := benchmarkBridge(t)
	err := b.executeVoice(voice.Plan{Actions: []voice.Action{{Kind: "layout", Value: "grid"}, {Kind: "sidebar", Value: "hide"}}})
	if err != nil || b.session().Sidebar || b.session().LayoutHint == nil {
		t.Fatalf("%v", err)
	}
}

func TestVoiceLiteralDictationDeliversOnceAndEnterDoesNotPaste(t *testing.T) {
	t.Setenv("FEATHER_VOICE_AGENT_TEST", "1")
	cfg := config.Defaults()
	cfg.Shell = []string{os.Args[0], "-test.run=^TestVoiceAgentHelper$"}
	sessions := core.NewSessions(cfg, core.NewNotifier())
	t.Cleanup(sessions.Shutdown)
	sessions.Resize(tiling.Rect(0, 0, 160, 40))
	s := sessions.Active()
	if _, err := s.OpenAgent("shell", nil); err != nil {
		t.Fatal(err)
	}
	p := s.Focused()
	var replies []map[string]any
	b := &bridge{sessions: sessions, emitEvent: func(_ string, v any) { replies = append(replies, v.(map[string]any)) }}
	first := inbound{RequestID: "insert-1", Do: "dictate", ID: int(p.ID), Owner: p.Owner(), Text: "fix the tests"}
	b.applyVoice(first)
	b.applyVoice(first) // Replayed transport request must only repeat its acknowledgement.
	b.applyVoice(inbound{RequestID: "insert-2", Do: "dictate", ID: int(p.ID), Owner: p.Owner(), Text: " and update docs"})
	b.applyVoice(inbound{RequestID: "enter", Do: "enter", ID: int(p.ID), Owner: p.Owner()})
	for _, reply := range replies {
		if reply["error"] != "" {
			t.Fatalf("delivery failed: %v", reply)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		output := p.Text(0, 0, 25, 140)
		if strings.Contains(output, "ACK:fix the tests and update docs") {
			if strings.Contains(output, "ACK:fix the testsfix") {
				t.Fatal("repeated inserted text")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("agent did not receive composed dictation once: %s", p.Text(0, 0, 25, 140))
}

func TestVoiceLiteralRejectsBrowserExitedAndStaleTargets(t *testing.T) {
	for _, change := range []string{"browser", "generation", "session", "control"} {
		t.Run(change, func(t *testing.T) {
			b := benchmarkBridge(t)
			p := b.session().Pane(1001)
			msg := inbound{RequestID: "literal", Do: "dictate", ID: 1001, Owner: p.Owner(), Text: "hello"}
			switch change {
			case "browser":
				p.Spec.Kind = core.KindBrowser
			case "generation":
				p.Generation++
			case "session":
				b.sessions.New()
			case "control":
				msg.Text = "\x1b[2J"
			}
			var reply map[string]any
			b.emitEvent = func(_ string, v any) { reply = v.(map[string]any) }
			b.applyVoice(msg)
			if reply == nil || reply["error"] == "" {
				t.Fatalf("unsafe dictation accepted: %v", reply)
			}
		})
	}
}
