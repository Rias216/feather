package repo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const outputLimit = 512 * 1024

type limitedBuffer struct {
	bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := max(b.limit-b.Len(), 0)
	if n > remaining {
		b.truncated = true
		p = p[:remaining]
	}
	b.Buffer.Write(p)
	return n, nil
}

type commandResult struct {
	data      []byte
	truncated bool
}

func gitEnvironment(readonly bool) []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "GIT_") || upper == "GCM_INTERACTIVE" || upper == "SSH_ASKPASS" {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "GIT_EDITOR=true",
		"GIT_ASKPASS=", "SSH_ASKPASS=", "GCM_INTERACTIVE=never", "LC_ALL=C")
	if readonly {
		env = append(env, "GIT_OPTIONAL_LOCKS=0")
	}
	return env
}

func runGit(ctx context.Context, root string, input io.Reader, readonly bool, limit int, args ...string) (commandResult, error) {
	argv := []string{"--no-pager", "--literal-pathspecs", "-C", root,
		"-c", "color.ui=false", "-c", "core.quotepath=false", "-c", "core.fsmonitor=false",
		"-c", "core.askPass=", "-c", "credential.interactive=false",
		"-c", "submodule.recurse=false", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}
	argv = append(argv, args...)
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.Env = gitEnvironment(readonly)
	cmd.Stdin = input
	cmd.WaitDelay = 500 * time.Millisecond
	prepareGitCommand(cmd)
	stdout := &limitedBuffer{limit: limit}
	stderr := &limitedBuffer{limit: 16 * 1024}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	result := commandResult{data: stdout.Bytes(), truncated: stdout.truncated}
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return result, fmt.Errorf("git operation timed out")
		}
		return result, fmt.Errorf("git operation cancelled")
	}
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return result, fmt.Errorf("git is not installed")
		}
		message := strings.TrimSpace(stderr.String())
		if message == "" {
			message = strings.TrimSpace(stdout.String())
		}
		if message == "" {
			message = err.Error()
		}
		if len(message) > 8192 {
			message = message[:8192] + "…"
		}
		return result, fmt.Errorf("%s: %w", message, err)
	}
	return result, nil
}
