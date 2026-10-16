package voice

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Rias216/feather/internal/config"
)

const outputLimit = 128 << 10

type cappedBuffer struct{ bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > outputLimit {
		return 0, fmt.Errorf("voice provider output exceeds 128 KiB")
	}
	return b.Buffer.Write(p)
}

// Command supports both stdin-driven CLIs and CLIs with a prompt argument.
// Substitutions are single arguments; spoken text is never evaluated by a shell.
func Command(ctx context.Context, argv []string, model, language, prompt string) (*exec.Cmd, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, fmt.Errorf("no voice provider command configured")
	}
	args := append([]string(nil), argv...)
	for i := 1; i < len(args); i++ {
		args[i] = strings.NewReplacer("{model}", model, "{language}", language, "{prompt}", prompt).Replace(args[i])
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "FEATHER_VOICE_MODEL="+model, "FEATHER_VOICE_LANGUAGE="+language)
	cmd.Stdin = strings.NewReader(prompt)
	cmd.WaitDelay = 2 * time.Second
	prepare(cmd)
	return cmd, nil
}

func Interpret(ctx context.Context, cfg config.Voice, text string, w Workspace) (Plan, error) {
	if len(text) > 32000 {
		return Plan{}, fmt.Errorf("transcript exceeds 32000 bytes")
	}
	if len(cfg.Controller) == 0 {
		return Builtin(text, w)
	}
	// Common commands and literal prompt boundaries remain local even when a
	// controller is configured; microphone control must not depend on an LLM.
	if plan, err := Builtin(text, w); err == nil {
		return plan, nil
	}
	request, _ := json.Marshal(struct {
		Text      string    `json:"text"`
		Workspace Workspace `json:"workspace"`
	}{text, w})
	cmd, err := Command(ctx, cfg.Controller, cfg.Model, cfg.Language, Instructions+"\n"+string(request))
	if err != nil {
		return Plan{}, err
	}
	var out, stderr cappedBuffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Plan{}, ctx.Err()
		}
		return Plan{}, fmt.Errorf("voice controller failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return Decode(out.Bytes())
}

type SpeechEvent struct {
	Type string `json:"type"` // ready or transcript
	Text string `json:"text,omitempty"`
}

// Listen streams NDJSON so a local whisper/Vosk adapter can replace native STT
// without shipping an audio library or embedding model weights in feather.
func Listen(ctx context.Context, cfg config.Voice, emit func(SpeechEvent)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var startupTimedOut atomic.Bool
	startup := time.AfterFunc(20*time.Second, func() { startupTimedOut.Store(true); cancel() })
	defer startup.Stop()
	argv := []string(cfg.SpeechCommand)
	if len(argv) == 0 {
		var err error
		argv, err = nativeSpeech()
		if err != nil {
			return err
		}
	}
	cmd, err := Command(ctx, argv, cfg.SpeechModel, cfg.Language, "")
	if err != nil {
		return err
	}
	var stderr cappedBuffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return fmt.Errorf("start speech provider: %w", err)
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 4096), outputLimit)
	var protocolErr error
	ready := false
	for scanner.Scan() {
		var event SpeechEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			protocolErr = fmt.Errorf("speech provider must emit NDJSON: %w", err)
			break
		}
		if event.Type != "ready" && event.Type != "transcript" {
			protocolErr = fmt.Errorf("unknown speech event %q", event.Type)
			break
		}
		if len(event.Text) > 32000 {
			protocolErr = fmt.Errorf("speech transcript too long")
			break
		}
		if event.Type == "ready" {
			ready = true
			startup.Stop()
		}
		if event.Type == "transcript" && !ready {
			protocolErr = fmt.Errorf("speech provider must emit ready before transcripts")
			break
		}
		if event.Type == "transcript" && strings.TrimSpace(event.Text) == "" {
			continue
		}
		emit(event)
	}
	if scanner.Err() != nil {
		protocolErr = scanner.Err()
	}
	if protocolErr != nil {
		_ = cmd.Cancel()
	}
	err = cmd.Wait()
	if startupTimedOut.Load() {
		return fmt.Errorf("speech provider did not become ready within 20 seconds; check microphone access and provider configuration")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if protocolErr != nil {
		return protocolErr
	}
	if err != nil {
		return fmt.Errorf("speech provider failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if !ready {
		return fmt.Errorf("speech provider exited before becoming ready; it must emit {\"type\":\"ready\"} after opening the microphone")
	}
	return nil
}
