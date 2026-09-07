package voice

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in hardware-independent smoke test of the actual Windows speech script.
// Synthesis writes a fixture WAV; no microphone is opened and no audio plays.
func TestWindowsSpeechFromWave(t *testing.T) {
	if os.Getenv("FEATHER_TEST_SPEECH") != "1" {
		t.Skip("set FEATHER_TEST_SPEECH=1 to test installed Windows speech")
	}
	t.Setenv("FEATHER_VOICE_TEST_WAVE", filepath.Join(t.TempDir(), "speech.wav"))
	preamble := `Add-Type -AssemblyName System.Speech
$synth = New-Object System.Speech.Synthesis.SpeechSynthesizer
$synth.SetOutputToWaveFile($env:FEATHER_VOICE_TEST_WAVE)
$synth.Speak('select window two')
$synth.Dispose()
`
	script := strings.ReplaceAll(nativeScript, "$engine.SetInputToDefaultAudioDevice()", "$engine.SetInputToWaveFile($env:FEATHER_VOICE_TEST_WAVE)")
	script = strings.ReplaceAll(script, "while ($true)", "if ($true)")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd, err := Command(ctx, []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", preamble + script}, "", "en-US", "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !strings.Contains(string(out), `"type":"ready"`) || !strings.Contains(string(out), `"type":"transcript"`) {
		t.Fatalf("speech did not produce a transcript: %s", out)
	}
	t.Logf("native speech output: %s", out)
}
