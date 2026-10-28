package voice

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestManagedSpeechFromWave(t *testing.T) {
	wave := os.Getenv("FEATHER_TEST_SPEECH_WAVE")
	if wave == "" {
		t.Skip("set FEATHER_TEST_SPEECH_WAVE to a 16 kHz PCM fixture for the neural speech smoke test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ready, partial := false, false
	var heard []string
	err := managedSpeech(ctx, "moonshine-small", "en", "Codex,Claude,Peanut", wave, func(event SpeechEvent) {
		switch event.Type {
		case "ready":
			ready = true
		case "partial":
			if event.Text != "" {
				partial = true
			}
		case "transcript":
			heard = append(heard, event.Text)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ready || !partial || !strings.Contains(strings.ToLower(strings.Join(heard, " ")), "codex") {
		t.Fatalf("missing live or final recognition: ready=%v partial=%v final=%v", ready, partial, heard)
	}
	t.Logf("streamed partials and final neural transcript: %v", heard)
}
