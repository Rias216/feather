//go:build !windows

package apphost

import "os/exec"

func configureNativeWorker(cmd *exec.Cmd) {}
