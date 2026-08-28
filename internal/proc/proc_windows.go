//go:build windows

package proc

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func snapshot() []Entry {
	handle, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(handle)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(handle, &entry); err != nil {
		return nil
	}

	out := make([]Entry, 0, 256)
	for {
		out = append(out, Entry{
			PID:  int(entry.ProcessID),
			PPID: int(entry.ParentProcessID),
			Name: syscall.UTF16ToString(entry.ExeFile[:]),
		})
		if err := windows.Process32Next(handle, &entry); err != nil {
			return out
		}
	}
}
