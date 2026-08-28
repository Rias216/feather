package browse

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func configurePipes(cmd *exec.Cmd, read, write *os.File) {
	cmd.Args = append(cmd.Args, fmt.Sprintf("--remote-debugging-io-pipes=%d,%d", read.Fd(), write.Fd()))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(read.Fd()), syscall.Handle(write.Fd())}}
}
