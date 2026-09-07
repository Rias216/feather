package voice

import (
	"context"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Cancel = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		kill := exec.CommandContext(ctx, "taskkill.exe", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
		kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = kill.Run()
		return cmd.Process.Kill()
	}
}

func nativeSpeech() ([]string, error) {
	return []string{"powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", nativeScript}, nil
}

// No transcription service or audio upload: System.Speech uses an installed
// Windows recognizer and the default microphone. Only final text leaves it.
const nativeScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
Add-Type -AssemblyName System.Speech
$engine = $null
try {
  $installed = @([System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers())
  if ($installed.Count -eq 0) { throw 'No Windows speech recognizer installed. Install a Windows speech language or configure voice.speech_command.' }
  if ($env:FEATHER_VOICE_LANGUAGE) {
    $culture = [System.Globalization.CultureInfo]::GetCultureInfo($env:FEATHER_VOICE_LANGUAGE)
    $engine = New-Object System.Speech.Recognition.SpeechRecognitionEngine($culture)
  } else {
    $engine = New-Object System.Speech.Recognition.SpeechRecognitionEngine($installed[0])
  }
  $engine.LoadGrammar((New-Object System.Speech.Recognition.DictationGrammar))
  $engine.SetInputToDefaultAudioDevice()
  $engine.EndSilenceTimeout = [TimeSpan]::FromMilliseconds(900)
  [Console]::WriteLine('{"type":"ready"}')
  while ($true) {
    $result = $engine.Recognize([TimeSpan]::FromSeconds(10))
    if ($null -ne $result -and $result.Text) {
      [Console]::WriteLine((@{type='transcript';text=$result.Text} | ConvertTo-Json -Compress))
    }
  }
} catch {
  [Console]::Error.WriteLine($_.Exception.Message)
  exit 1
} finally {
  if ($null -ne $engine) { $engine.Dispose() }
}
`
