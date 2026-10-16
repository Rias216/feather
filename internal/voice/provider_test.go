package voice

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
)

func TestVoiceHelperProcess(t *testing.T) {
	if os.Getenv("FEATHER_VOICE_TEST_HELPER") != "1" {
		return
	}
	switch os.Getenv("FEATHER_VOICE_MODEL") {
	case "plan":
		b, _ := io.ReadAll(os.Stdin)
		if !strings.Contains(string(b), Instructions) || !strings.Contains(string(b), `"active":1`) {
			os.Exit(3)
		}
		fmt.Print(`{"actions":[{"kind":"focus","pane":25}]}`)
	case "listen":
		fmt.Println(`{"type":"ready"}`)
		fmt.Println(`{"type":"transcript","text":"select window two"}`)
	case "bad":
		fmt.Println("not JSON")
	case "long":
		fmt.Print(strings.Repeat("x", outputLimit+1))
	case "wait":
		for {
			time.Sleep(time.Second)
		}
	case "stdin":
		s := bufio.NewScanner(os.Stdin)
		for s.Scan() {
			fmt.Println(s.Text())
		}
	}
	os.Exit(0)
}
func helper(t *testing.T) []string {
	t.Helper()
	t.Setenv("FEATHER_VOICE_TEST_HELPER", "1")
	return []string{os.Args[0], "-test.run=^TestVoiceHelperProcess$"}
}
func TestControllerProtocol(t *testing.T) {
	p, err := Interpret(context.Background(), config.Voice{Controller: helper(t), Model: "plan"}, "select second window", workspace())
	if err != nil || len(p.Actions) != 1 || p.Actions[0].Pane != 25 {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestBuiltinCommandsBypassConfiguredController(t *testing.T) {
	cfg := config.Voice{Controller: []string{"feather-provider-that-does-not-exist"}}
	for _, text := range []string{"select window two", "prompt: Keep this literal!", "press enter"} {
		if _, err := Interpret(context.Background(), cfg, text, workspace()); err != nil {
			t.Fatalf("built-in %q called controller: %v", text, err)
		}
	}
	if _, err := Interpret(context.Background(), cfg, "a request needing a language model", workspace()); err == nil {
		t.Fatal("unrecognized text did not reach the configured controller")
	}
}

func TestSpeechRequiresReadyBeforeExit(t *testing.T) {
	err := Listen(context.Background(), config.Voice{SpeechCommand: helper(t), SpeechModel: "silent"}, func(SpeechEvent) {})
	if err == nil || !strings.Contains(err.Error(), "before becoming ready") {
		t.Fatalf("silent provider exit: %v", err)
	}
}
func TestSpeechStream(t *testing.T) {
	var events []SpeechEvent
	err := Listen(context.Background(), config.Voice{SpeechCommand: helper(t), SpeechModel: "listen"}, func(e SpeechEvent) { events = append(events, e) })
	if err != nil || len(events) != 2 || events[1].Text != "select window two" {
		t.Fatalf("%+v %v", events, err)
	}
}
func TestProviderCancellationAndOutputBounds(t *testing.T) {
	argv := helper(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Interpret(ctx, config.Voice{Controller: argv, Model: "wait"}, "hello", workspace())
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("cancellation failed: %v", err)
	}
	for _, model := range []string{"bad", "long"} {
		_, err := Interpret(context.Background(), config.Voice{Controller: argv, Model: model}, "hello", workspace())
		if err == nil {
			t.Fatalf("accepted %s output", model)
		}
	}
}
func TestCommandSubstitutionDoesNotInvokeShell(t *testing.T) {
	text := "a `whoami` $(secret) \"quoted\""
	cmd, err := Command(context.Background(), []string{"tool", "--model", "{model}", "{prompt}"}, "model x", "", text)
	if err != nil || len(cmd.Args) != 4 || cmd.Args[2] != "model x" || cmd.Args[3] != text {
		t.Fatalf("%+v %v", cmd, err)
	}
}
