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

type cappedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	limit := b.limit
	if limit == 0 {
		limit = outputLimit
	}
	if b.Len()+len(p) > limit {
		return 0, fmt.Errorf("voice provider output exceeds %d KiB", limit>>10)
	}
	return b.Buffer.Write(p)
}

// Command supports both stdin-driven CLIs and CLIs with a prompt argument.
// Substitutions are single arguments; spoken text is never evaluated by a shell.
func Command(ctx context.Context, argv []string, model, language, prompt string) (*exec.Cmd, error) {
	return commandWithReasoning(ctx, argv, model, language, "", prompt)
}

func commandWithReasoning(ctx context.Context, argv []string, model, language, reasoning, prompt string) (*exec.Cmd, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, fmt.Errorf("no voice provider command configured")
	}
	args := append([]string(nil), argv...)
	for i := 1; i < len(args); i++ {
		args[i] = strings.NewReplacer("{model}", model, "{reasoning}", reasoning, "{language}", language, "{prompt}", prompt).Replace(args[i])
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "FEATHER_VOICE_MODEL="+model, "FEATHER_VOICE_LANGUAGE="+language, "FEATHER_VOICE_REASONING="+reasoning)
	cmd.Stdin = strings.NewReader(prompt)
	cmd.WaitDelay = 2 * time.Second
	prepare(cmd)
	return cmd, nil
}

func Interpret(ctx context.Context, cfg config.Voice, text string, w Workspace) (Plan, error) {
	if len(text) > 32000 {
		return Plan{}, fmt.Errorf("transcript exceeds 32000 bytes")
	}
	request, _ := json.Marshal(struct {
		Text      string    `json:"text"`
		Workspace Workspace `json:"workspace"`
	}{text, w})
	return interpretHarness(ctx, cfg, Instructions+"\n"+string(request))
}

type SpeechEvent struct {
	Type string `json:"type"` // ready, partial, or final transcript
	Text string `json:"text,omitempty"`
}

func SpeechTerms(terms []string) []string {
	result := []string{}
	seen := map[string]bool{}
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" || len(term) > 128 || strings.ContainsAny(term, ",\x00\r\n") || seen[strings.ToLower(term)] {
			continue
		}
		seen[strings.ToLower(term)] = true
		result = append(result, term)
		if len(result) == 64 {
			break
		}
	}
	return result
}

// Listen streams NDJSON from a managed neural worker or an external adapter.
func Listen(ctx context.Context, cfg config.Voice, emit func(SpeechEvent)) error {
	return ListenWithTerms(ctx, cfg, nil, emit)
}

func ListenWithTerms(ctx context.Context, cfg config.Voice, terms []string, emit func(SpeechEvent)) error {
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
	cmd.Env = append(cmd.Env, "FEATHER_VOICE_TERMS="+strings.Join(terms, ","))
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
		if event.Type != "ready" && event.Type != "preparing" && event.Type != "partial" && event.Type != "transcript" {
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
		if event.Type == "preparing" && !ready {
			startup.Reset(10 * time.Minute)
		}
		if (event.Type == "transcript" || event.Type == "partial") && !ready {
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
