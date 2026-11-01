//go:build windows

package apphost

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func isolatedExec(ctx context.Context, d *privateDesktop, req Request) (any, bool, error) {
	if d == nil || d.isolation == nil {
		return nil, false, nil
	}
	c := d.isolation
	root := os.Getenv("SystemRoot")
	path := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	args := []string{"-NoProfile", "-NonInteractive", "-Command", "try { New-PSDrive -Name App -PSProvider FileSystem -Root $env:FEATHER_APP_DATA -Scope Global -ErrorAction Stop | Out-Null; Set-Location App:\\ -ErrorAction Stop } catch { [Console]::Error.WriteLine($_.ToString()); exit 1 }; " + req.Text}
	switch strings.ToLower(req.Shell) {
	case "cmd", "cmd.exe":
		path = filepath.Join(root, "System32", "cmd.exe")
		args = []string{"/d", "/s", "/c", req.Text}
	case "pwsh", "pwsh.exe":
		path = filepath.Join(c.code, "pwsh.exe")
		if _, err := os.Stat(path); err != nil {
			path, err = execIsolationPath("pwsh.exe")
			if err != nil {
				return nil, true, fmt.Errorf("isolated pwsh requires a readable installation or app package; use powershell or cmd: %w", err)
			}
		}
		if err := isolationSafePath(path); err != nil {
			return nil, true, fmt.Errorf("pwsh app execution aliases cannot be owned by the private session; use powershell, cmd or an unpackaged pwsh installation: %w", err)
		}
	case "", "powershell", "powershell.exe":
	default:
		return nil, true, fmt.Errorf("unsupported isolated shell %q", req.Shell)
	}
	// Capture through the same open file handle, never by reopening a path
	// that an untrusted app could replace with a link to a host file.
	outputName := ".script-output-" + isolationRandomName()
	out, err := c.data.OpenFile(outputName, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, true, err
	}
	defer c.data.Remove(outputName)
	defer out.Close()
	if err := windows.SetHandleInformation(windows.Handle(out.Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		return nil, true, err
	}
	security := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
	name, _ := windows.UTF16PtrFromString("NUL")
	input, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, &security, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, true, err
	}
	defer windows.CloseHandle(input)
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, true, err
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return nil, true, err
	}
	d.accessMu.Lock()
	if d.closed {
		d.accessMu.Unlock()
		return nil, true, fmt.Errorf("app isolation is closed")
	}
	process, err := c.startProcess(path, args, "WinSta0\\"+d.name, []windows.Handle{d.job, job}, windows.Handle(out.Fd()), input)
	d.accessMu.Unlock()
	if err != nil {
		return nil, true, err
	}
	windows.CloseHandle(process.Thread)
	defer windows.CloseHandle(process.Process)
	done := make(chan struct{})
	go func() { windows.WaitForSingleObject(process.Process, windows.INFINITE); close(done) }()
	select {
	case <-ctx.Done():
		_ = windows.TerminateJobObject(job, 1)
		<-done
	case <-done:
	}
	// Close the nested job before reading so background children cannot keep
	// changing the script result or outlive a cancelled command.
	_ = windows.TerminateJobObject(job, 0)
	var exitCode uint32
	_ = windows.GetExitCodeProcess(process.Process, &exitCode)
	if _, err := out.Seek(0, io.SeekStart); err != nil {
		return nil, true, err
	}
	const limit = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(out, limit+1))
	if err != nil {
		return nil, true, err
	}
	result := map[string]any{"output": string(raw[:min(len(raw), limit)]), "exitCode": exitCode, "isolated": true}
	if len(raw) > limit {
		result["truncated"] = true
	}
	if ctx.Err() != nil {
		result["error"] = ctx.Err().Error()
	} else if exitCode != 0 {
		result["error"] = fmt.Sprintf("exit status %d", exitCode)
	}
	return result, true, nil
}
