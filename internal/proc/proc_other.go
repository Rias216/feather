//go:build !windows

package proc

import (
	"os/exec"
	"strconv"
	"strings"
)

// snapshot shells out to ps. Reading /proc directly would be faster and would
// also only work on Linux; ps is the one interface every unix agrees on, and it
// runs once a second.
func snapshot() []Entry {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil
	}
	var entries []Entry
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			continue
		}
		entries = append(entries, Entry{PID: pid, PPID: ppid, Name: strings.Join(fields[2:], " ")})
	}
	return entries
}
