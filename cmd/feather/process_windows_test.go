//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/aymanbagabas/go-pty"
	"golang.org/x/sys/windows"
)

const ownershipHelperEnv = "FEATHER_TEST_PROCESS_ROLE"

type ownershipProof struct {
	Child, Grandchild int
	HandleFlags       uint32
	ChildOwned        bool
	GrandchildOwned   bool
}

func TestProcessOwnershipLifetime(t *testing.T) {
	for _, mode := range []string{"normal", "forced", "orphan", "nested", "pty"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			cmd := ownershipHelperCommand("owner", mode, dir)
			stderr := filepath.Join(dir, "stderr")
			log, err := os.Create(stderr)
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			cmd.Stderr = log
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill() }()
			var proof ownershipProof
			if err := waitOwnershipFile(filepath.Join(dir, "ready"), &proof); err != nil {
				data, _ := os.ReadFile(stderr)
				t.Fatalf("owner startup: %v\n%s", err, data)
			}
			if proof.HandleFlags&windows.HANDLE_FLAG_INHERIT != 0 {
				t.Fatal("job handle must not be inherited, or children could keep the job alive")
			}
			if !proof.ChildOwned || !proof.GrandchildOwned {
				t.Fatalf("missing job membership: %+v", proof)
			}
			var descendants []windows.Handle
			for _, pid := range []int{proof.Child, proof.Grandchild} {
				if mode == "orphan" && pid == proof.Child {
					continue
				}
				h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
				if err != nil {
					t.Fatal(err)
				}
				descendants = append(descendants, h)
				defer windows.CloseHandle(h)
				defer windows.TerminateProcess(h, 1)
			}
			if mode == "normal" {
				if err := os.WriteFile(filepath.Join(dir, "exit"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			err = cmd.Wait()
			if mode == "normal" && err != nil {
				t.Fatal(err)
			}
			for _, handle := range descendants {
				state, err := windows.WaitForSingleObject(handle, 5000)
				if err != nil || state != windows.WAIT_OBJECT_0 {
					t.Fatalf("descendant survived Feather exit: wait=%d err=%v", state, err)
				}
			}
		})
	}
}

func ownershipHelperCommand(role, mode, dir string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessOwnershipHelper$", "--", mode, dir)
	cmd.Env = append(os.Environ(), ownershipHelperEnv+"="+role)
	return cmd
}

func TestProcessOwnershipRestrictedAncestor(t *testing.T) {
	dir := t.TempDir()
	cmd := ownershipHelperCommand("restricted", "restricted", dir)
	cmd.Env = append(cmd.Env, "LocalAppData="+dir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("restricted startup: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Join(dir, "continued")); err != nil {
		t.Fatalf("startup did not continue: %v", err)
	}
	// Current Windows versions may accept nesting beneath a UI-limited job.
	// Both successful containment and best-effort startup are valid outcomes.
	if _, err := os.Stat(filepath.Join(dir, "contained")); err == nil {
		t.Log("Windows supports lifetime-job nesting under this UI-limited ancestor")
		return
	}
	assertOwnershipDiagnostic(t, dir)
}

func TestProcessOwnershipFailureContinuesStartup(t *testing.T) {
	dir := t.TempDir()
	cmd := ownershipHelperCommand("failure", "failure", dir)
	cmd.Env = append(cmd.Env, "LocalAppData="+dir)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fallback startup: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Join(dir, "continued")); err != nil {
		t.Fatalf("startup did not continue: %v", err)
	}
	assertOwnershipDiagnostic(t, dir)
}

func assertOwnershipDiagnostic(t *testing.T, dir string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "feather", "process.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "own process tree:") || !strings.Contains(string(data), "using session cleanup") {
		t.Fatalf("missing actionable persistent diagnostic: %s", data)
	}
}

// Run the ownership operation only in disposable subprocesses: assigning the
// test runner itself would also contain unrelated tests and their children.
func TestProcessOwnershipHelper(t *testing.T) {
	role := os.Getenv(ownershipHelperEnv)
	if role == "" {
		return
	}
	mode, dir := os.Args[len(os.Args)-2], os.Args[len(os.Args)-1]
	if role == "failure" {
		// Exercise an actual Win32 assignment error with an invalid process
		// handle, then feed that setup result into the normal startup policy.
		processOwnership.Do(func() {
			processOwnership.job, processOwnership.err = newProcessLifetimeJob(0)
		})
		if processOwnership.err == nil || processOwnership.job != 0 {
			t.Fatal("invalid process assignment must fail without retaining a job")
		}
		initializeProcessOwnership()
		if err := os.WriteFile(filepath.Join(dir, "continued"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if role == "restricted" {
		job, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(job)
		// Exercise an ancestor UI limit used by process sandboxes. EXITWINDOWS
		// imposes no restriction on this helper's file/process operations.
		limits := uint32(windows.JOB_OBJECT_UILIMIT_EXITWINDOWS)
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectBasicUIRestrictions,
			uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
			t.Fatal(err)
		}
		if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
			t.Fatal(err)
		}
		initializeProcessOwnership()
		if processOwnership.err == nil {
			if err := os.WriteFile(filepath.Join(dir, "contained"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "continued"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if role == "grandchild" {
		for {
			time.Sleep(time.Second)
		}
	}
	if role == "child" {
		if mode == "nested" {
			if err := ownProcesses(); err != nil {
				t.Fatal(err)
			}
		}
		grandchild := ownershipHelperCommand("grandchild", mode, dir)
		if err := grandchild.Start(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "grandchild"), []byte(strconv.Itoa(grandchild.Process.Pid)), 0600); err != nil {
			t.Fatal(err)
		}
		if mode == "orphan" {
			return
		}
		_ = grandchild.Wait()
		return
	}
	if err := ownProcesses(); err != nil {
		t.Fatal(err)
	}
	if err := ownProcesses(); err != nil { // initialization is idempotent
		t.Fatal(err)
	}
	child := ownershipHelperCommand("child", mode, dir)
	var childPID int
	if mode == "pty" {
		tty, err := pty.New()
		if err != nil {
			t.Fatal(err)
		}
		defer tty.Close()
		command := tty.Command(child.Path, child.Args[1:]...)
		command.Env = child.Env
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		childPID = command.Process.Pid
	} else {
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		childPID = child.Process.Pid
	}
	var grandchild int
	if err := waitOwnershipFile(filepath.Join(dir, "grandchild"), &grandchild); err != nil {
		t.Fatal(err)
	}
	proof := ownershipProof{Child: childPID, Grandchild: grandchild}
	getHandleInformation := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetHandleInformation")
	if ok, _, err := getHandleInformation.Call(uintptr(processOwnership.job), uintptr(unsafe.Pointer(&proof.HandleFlags))); ok == 0 {
		t.Fatal(err)
	}
	member := func(pid int) bool {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
		var contained int32
		isProcessInJob := windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")
		if ok, _, err := isProcessInJob.Call(uintptr(h), uintptr(processOwnership.job), uintptr(unsafe.Pointer(&contained))); ok == 0 {
			t.Fatal(err)
		}
		return contained != 0
	}
	proof.GrandchildOwned = member(grandchild)
	proof.ChildOwned = member(childPID)
	if mode == "orphan" {
		_ = child.Wait()
	}
	data, _ := json.Marshal(proof)
	if err := os.WriteFile(filepath.Join(dir, "ready"), data, 0600); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "exit")); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitOwnershipFile(path string, value any) error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, value) == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("timed out reading %s", path)
}
