package voice

import (
	"context"
	"encoding/json"
	"flag"
	"os"
)

const DefaultSpeechModel = "moonshine-small"

// Worker is a hidden child process, separate from the terminal PTYs and GUI.
// The managed runtime talks NDJSON just like an optional external adapter.
func Worker(args []string) error {
	flags := flag.NewFlagSet("voice-worker", flag.ContinueOnError)
	model := flags.String("model", os.Getenv("FEATHER_VOICE_MODEL"), "local model")
	language := flags.String("language", os.Getenv("FEATHER_VOICE_LANGUAGE"), "speech language")
	wave := flags.String("input-wav", "", "transcribe a 16 kHz mono WAV fixture instead of a microphone")
	if err := flags.Parse(args); err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	return managedSpeech(context.Background(), *model, *language, os.Getenv("FEATHER_VOICE_TERMS"), *wave, func(event SpeechEvent) { _ = encoder.Encode(event) })
}
