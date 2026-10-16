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
$engine = $null
$stage = 'loading Windows speech components'
try {
  Add-Type -AssemblyName System.Speech
  $installed = @([System.Speech.Recognition.SpeechRecognitionEngine]::InstalledRecognizers())
  if ($installed.Count -eq 0) { throw 'No Windows desktop speech recognizer is installed. Install a speech language in Windows Settings > Time & language > Speech, or configure voice.speech_command.' }
  $selected = $installed[0]
  if ($env:FEATHER_VOICE_LANGUAGE) {
    $selected = @($installed | Where-Object { $_.Culture.Name -eq $env:FEATHER_VOICE_LANGUAGE }) | Select-Object -First 1
    if ($null -eq $selected) { throw ('Speech language ' + $env:FEATHER_VOICE_LANGUAGE + ' is not installed. Available: ' + (($installed | ForEach-Object { $_.Culture.Name }) -join ', ') + '. Set voice.language to an installed language or leave it empty.') }
  } else {
    $preferred = @($installed | Where-Object { $_.Culture.Name -eq [System.Globalization.CultureInfo]::CurrentUICulture.Name }) | Select-Object -First 1
    if ($null -ne $preferred) { $selected = $preferred }
  }
  $stage = 'starting the installed recognizer'
  $engine = New-Object System.Speech.Recognition.SpeechRecognitionEngine($selected)
  $engine.LoadGrammar((New-Object System.Speech.Recognition.DictationGrammar))
  $stage = 'opening the default microphone (check Windows microphone privacy access and the selected input device)'
  $engine.SetInputToDefaultAudioDevice()
  $engine.EndSilenceTimeout = [TimeSpan]::FromMilliseconds(900)
  $stage = 'recognizing speech'
  [Console]::WriteLine('{"type":"ready"}')
  while ($true) {
    $result = $engine.Recognize([TimeSpan]::FromSeconds(10))
    if ($null -ne $result -and $result.Text) {
      [Console]::WriteLine((@{type='transcript';text=$result.Text} | ConvertTo-Json -Compress))
    }
  }
} catch {
  [Console]::Error.WriteLine(('Windows speech failed while ' + $stage + ': ' + $_.Exception.Message))
  exit 1
} finally {
  if ($null -ne $engine) { $engine.Dispose() }
}
`
