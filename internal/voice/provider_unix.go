//go:build !windows

package voice

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
)

func managedSpeech(context.Context, string, string, string, string, func(SpeechEvent)) error {
	return fmt.Errorf("select a neural speech adapter for this platform in Settings > Voice controller")
}

func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
func nativeSpeech() ([]string, error) {
	return nil, fmt.Errorf("configure voice.speech_command with a speech provider on this platform; typed voice commands are available now")
}
