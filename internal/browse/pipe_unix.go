//go:build !windows

package browse

import (
	"os"
	"os/exec"
)

func configurePipes(cmd *exec.Cmd, read, write *os.File) { cmd.ExtraFiles = []*os.File{read, write} }
