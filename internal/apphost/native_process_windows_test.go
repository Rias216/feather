//go:build windows

package apphost

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestNativeWorkerNoConsolePreservesStdio(t *testing.T) {
	if os.Getenv("FEATHER_TEST_NO_CONSOLE") == "1" {
		window, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		if window != 0 {
			t.Fatal("native worker still owns a console")
		}
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(os.Stdout, "stdio:"+line)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeWorkerNoConsolePreservesStdio$")
	cmd.Env = append(os.Environ(), "FEATHER_TEST_NO_CONSOLE=1")
	cmd.Stdin = strings.NewReader("roundtrip\n")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	configureNativeWorker(cmd)
	if cmd.SysProcAttr.CreationFlags&windows.CREATE_NEW_PROCESS_GROUP == 0 {
		t.Fatal("existing process creation flags were lost")
	}
	output, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "stdio:roundtrip\n") {
		t.Fatalf("console-free stdio roundtrip: %v\n%s", err, output)
	}
}

func TestNativeWorkerNoConsoleRPC(t *testing.T) {
	if os.Getenv("FEATHER_NATIVE_HOST") == "" {
		t.Skip("set FEATHER_NATIVE_HOST to a built native worker or its directory")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	binary, err := nativeHostExecutable(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary)
	configureNativeWorker(cmd)
	// Invalid targets exercise multiple requests through the resident RPC
	// loop without attaching to or reading any desktop application.
	cmd.Stdin = strings.NewReader("{\"method\":\"inspect\",\"hwnd\":0}\n{\"method\":\"inspect\",\"hwnd\":0}\n")
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var reply struct {
		OK    bool   `json:"ok"`
		Code  string `json:"code"`
		Error string `json:"error"`
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two native RPC replies: %s", output)
	}
	for _, line := range lines {
		if err := json.Unmarshal([]byte(line), &reply); err != nil || reply.OK || reply.Code != "provider_error" || reply.Error == "" {
			t.Fatalf("native RPC did not preserve redirected stdio: %v %s", err, output)
		}
	}
}
