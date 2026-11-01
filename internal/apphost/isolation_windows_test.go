//go:build windows

package apphost

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestPrivateWorkspacePermissions(t *testing.T) {
	t.Run("native", func(t *testing.T) { testPrivateWorkspacePermissions(t, false, false) })
	t.Run("chromium-profile", func(t *testing.T) { testPrivateWorkspacePermissions(t, true, false) })
	t.Run("installation-package", func(t *testing.T) { testPrivateWorkspacePermissions(t, true, true) })
}

func testPrivateWorkspacePermissions(t *testing.T, privatePath, fullInstallation bool) {
	probe := os.Getenv("FEATHER_ISOLATION_PROBE")
	if probe == "" {
		t.Skip("set FEATHER_ISOLATION_PROBE to scripts/fixtures/app-isolation.cpp build")
	}
	var packageDir string
	if privatePath {
		// The native boundary fixture accepts unknown runtime switches. Give it
		// a recognized name to exercise exactly the Chromium launch adapter.
		contents, err := os.ReadFile(probe)
		if err != nil {
			t.Fatal(err)
		}
		installation := t.TempDir()
		version := filepath.Join(installation, "app-1.2.3")
		if err := os.MkdirAll(version, 0700); err != nil {
			t.Fatal(err)
		}
		probe = filepath.Join(version, "DiscordCanary.exe")
		if err := os.WriteFile(probe, contents, 0600); err != nil {
			t.Fatal(err)
		}
		if fullInstallation {
			packageDir = installation
			if err := os.WriteFile(filepath.Join(installation, "installer.db"), []byte("private installation metadata"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("FEATHER_ISOLATION_SECRET", "must-never-reach-app")
	hostFile := filepath.Join(t.TempDir(), "user-secret.txt")
	if err := os.WriteFile(hostFile, []byte("host secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	other, err := createPrivateWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer other.close()
	otherFile := filepath.Join(other.state, "other-secret.txt")
	if err := os.WriteFile(otherFile, []byte("other secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	baseline, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal("host listener is not reachable for the unrestricted control", err)
	}
	accepted, err := listener.Accept()
	baseline.Close()
	if err != nil {
		t.Fatal(err)
	}
	accepted.Close()
	connected := make(chan bool, 1)
	go func() {
		connection, err := listener.Accept()
		if err == nil {
			connection.Close()
			connected <- true
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	started := time.Now()
	args := []string{"--host-file=" + hostFile, "--other-file=" + otherFile, fmt.Sprintf("--host-pid=%d", os.Getpid()), fmt.Sprintf("--port=%d", listener.Addr().(*net.TCPAddr).Port), "--child"}
	if privatePath {
		args = append(args, "--skip-clipboard-probe")
	}
	if pwsh, err := execIsolationPath("pwsh.exe"); err == nil {
		args = append(args, "--child-exe="+pwsh)
	}
	_, desktop, _, err := startHostedAppWithPackage(ctx, probe, args, "isolated", packageDir)
	if err != nil {
		t.Fatal(err)
	}
	defer desktop.close()
	var report string
	for report == "" {
		if raw, err := os.ReadFile(filepath.Join(desktop.isolation.state, "report.txt")); err == nil {
			report = string(raw)
			break
		}
		select {
		case <-ctx.Done():
			raw, _ := os.ReadFile(filepath.Join(desktop.isolation.state, "trace.txt"))
			t.Fatalf("probe timed out: %s", raw)
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Logf("launch + ready %s; probe: %s", time.Since(started), report)
	results := map[string]int{}
	for _, pair := range strings.Split(report, ";") {
		key, value, ok := strings.Cut(pair, "=")
		if ok {
			results[key], _ = strconv.Atoi(value)
		}
	}
	if results["privateData"] != 1 {
		t.Errorf("fresh private profile missing: %s", report)
	}
	for _, name := range []string{"appContainer", "childContainer", "capabilities", "internetClient", "inheritedSecret", "ownWrite", "childStart", "hostRead", "hostWrite", "otherRead", "hostProcess", "hostDesktop", "codeDelete", "hostHardlink", "hardlinkRead", "network"} {
		if n, ok := results[name]; !ok || n != 0 {
			t.Errorf("%s = %d, want regular Windows access (present=%v); %s", name, n, ok, report)
		}
	}
	if results["codeWrite"] != 0 && results["codeWrite"] != 32 {
		t.Errorf("private executable access failed: %s", report)
	}
	wantClipboard := 5
	if privatePath {
		wantClipboard = -1
	}
	if results["clipboard"] != wantClipboard {
		t.Errorf("clipboard policy = %d, want %d: %s", results["clipboard"], wantClipboard, report)
	}
	var ui uint32
	if err := windows.QueryInformationJobObject(desktop.job, windows.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&ui)), uint32(unsafe.Sizeof(ui)), nil); err != nil {
		t.Fatal(err)
	}
	wantUI := uint32(6)
	if privatePath {
		wantUI = 0
	}
	if ui != wantUI || desktopIsolation(desktop).Clipboard != privatePath {
		t.Fatalf("job UI policy %d (want %d) or clipboard metadata is wrong", ui, wantUI)
	}
	if privatePath && (results["installWrite"] != 0 || results["versionDelete"] != 0) {
		t.Errorf("private installation is not writable: %s", report)
	}
	if fullInstallation && results["installerWrite"] != 0 {
		t.Errorf("private installer metadata is not writable: %s", report)
	}
	if start, ok := results["childExeStart"]; ok && start == 0 {
		if results["childExeContainer"] != 0 {
			t.Errorf("child unexpectedly entered AppContainer: %s", report)
		}
	}
	select {
	case <-connected:
	case <-time.After(time.Second):
		t.Error("private app could not reach the host listener")
	}
	if raw, err := os.ReadFile(hostFile); err != nil || string(raw) != "host secret" {
		t.Fatal("host sentinel changed", err)
	}
}

func TestPrivateWorkspaceScriptAndFiles(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	t.Setenv("FEATHER_ISOLATION_SECRET", "must-not-reach-script")
	m := NewManager()
	defer m.Close()
	m.Register("script-files", "script/files")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	value, err := m.Do(ctx, "script-files", Request{Action: "launch", Path: fixture})
	if err != nil {
		t.Fatal(err)
	}
	app := value.(Instance)
	if app.DataDir == "" || app.Isolation == nil || !app.Isolation.HostFiles || !app.Isolation.Network || app.Isolation.Clipboard {
		t.Fatalf("wrong isolation metadata: %+v", app)
	}
	input := filepath.Join(t.TempDir(), "source.txt")
	if err := os.WriteFile(input, []byte("selected input"), 0o600); err != nil {
		t.Fatal(err)
	}
	call := func(req Request) any {
		t.Helper()
		req.App = app.ID
		v, err := m.Do(ctx, "script-files", req)
		if err != nil {
			t.Fatal(req.Action, err)
		}
		return v
	}
	call(Request{Action: "import", Path: input, Destination: "input/source.txt", Window: app.HWND + 1})
	call(Request{Action: "import", Path: input, Destination: "with spaces/source.txt"})
	if _, err := m.Do(ctx, "script-files", Request{Action: "import", App: app.ID, Path: input, Destination: "input/source.txt"}); err == nil {
		t.Fatal("import overwrote a file")
	}
	shells := []string{"cmd", "powershell"}
	if _, err := execIsolationPath("pwsh.exe"); err == nil {
		shells = append(shells, "pwsh")
	}
	for _, shell := range shells {
		command := `type "with spaces\source.txt" & echo %FEATHER_ISOLATION_SECRET% & echo child-output>result.txt`
		if shell != "cmd" {
			command = `Get-Content -LiteralPath 'with spaces/source.txt'; Write-Output $env:FEATHER_ISOLATION_SECRET; 'child-output' | Set-Content result.txt`
		}
		value, err := m.Do(ctx, "script-files", Request{Action: "exec", App: app.ID, Shell: shell, Text: command})
		if shell == "pwsh" && err != nil && strings.Contains(err.Error(), "app execution aliases") {
			t.Log("installed pwsh is a Windows execution alias; private scripts require a directly owned executable")
			continue
		}
		if err != nil {
			t.Fatal(shell, err)
		}
		result := value.(map[string]any)
		t.Logf("%s: %v", shell, result)
		if result["isolated"] != true || result["error"] != nil || !strings.Contains(result["output"].(string), "selected input") || strings.Contains(result["output"].(string), "must-not-reach-script") {
			t.Fatalf("script was unrestricted or failed: %v", result)
		}
	}
	output := filepath.Join(t.TempDir(), "result.txt")
	nested := call(Request{Action: "exec", Shell: "cmd", Text: `powershell.exe -NoProfile -NonInteractive -Command "[Console]::Write('nested PowerShell ready')"`}).(map[string]any)
	if nested["error"] != nil || nested["output"] != "nested PowerShell ready" {
		t.Fatal("private scripts cannot resolve the built-in PowerShell", nested)
	}
	call(Request{Action: "export", Path: "result.txt", Destination: output})
	if raw, err := os.ReadFile(output); err != nil || !strings.Contains(string(raw), "child-output") {
		t.Fatal("exported wrong file", err)
	}
	if _, err := m.Do(ctx, "script-files", Request{Action: "export", App: app.ID, Path: "result.txt", Destination: output}); err == nil {
		t.Fatal("export overwrote a host file")
	}
	for _, path := range []string{`..\outside.txt`, input, `C:outside`, "NUL"} {
		if _, err := m.Do(ctx, "script-files", Request{Action: "export", App: app.ID, Path: path, Destination: filepath.Join(t.TempDir(), "outside.txt")}); err == nil {
			t.Fatal("escaped private files through", path)
		}
	}
	// Scripts have regular Windows access, while inheriting the private cwd
	// and profile instead of the agent's environment.
	hostRead := call(Request{Action: "exec", Shell: "cmd", Text: `type "` + input + `"`}).(map[string]any)
	if !strings.Contains(hostRead["output"].(string), "selected input") || hostRead["error"] != nil {
		t.Fatalf("script lost ordinary file access: %v", hostRead)
	}
	files := call(Request{Action: "files", Path: "input"}).(map[string]any)
	if len(files["files"].([]map[string]any)) != 1 {
		t.Fatalf("files: %v", files)
	}
	// A sandbox-controlled junction must not turn file exchange into a host
	// read/write broker. The root handle was pinned before starting the app.
	escapeTarget := t.TempDir()
	if err := os.WriteFile(filepath.Join(escapeTarget, "secret.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(app.DataDir, "escape")
	if raw, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", junction, escapeTarget).CombinedOutput(); err != nil {
		t.Fatalf("create adversarial junction: %v %s", err, raw)
	}
	defer os.Remove(junction)
	for _, req := range []Request{{Action: "export", App: app.ID, Path: "escape/secret.txt", Destination: filepath.Join(t.TempDir(), "leak.txt")}, {Action: "import", App: app.ID, Path: input, Destination: "escape/modified.txt"}} {
		if _, err := m.Do(ctx, "script-files", req); err == nil {
			t.Fatal("file exchange escaped through a junction", req.Action)
		}
	}
	if _, err := os.Stat(filepath.Join(escapeTarget, "modified.txt")); !os.IsNotExist(err) {
		t.Fatal("import wrote outside private data", err)
	}
	// Read the app process's token directly, independently of its reported UI.
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(app.PID))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	var flag, size uint32
	if err := windows.GetTokenInformation(token, 29, (*byte)(unsafe.Pointer(&flag)), 4, &size); err != nil || flag != 0 {
		t.Fatal("expected an ordinary Windows process", err, flag)
	}
	m.Revoke("script-files")
	if _, err := os.Stat(app.DataDir); !os.IsNotExist(err) {
		t.Fatal("isolation storage survived owner cleanup", err)
	}
}

func TestPrivateCopiesKeepSourcePermissionsAndSeparateState(t *testing.T) {
	source := filepath.Join(t.TempDir(), "tool.exe")
	if err := os.WriteFile(source, []byte("version one"), 0600); err != nil {
		t.Fatal(err)
	}
	originalACL, err := windows.GetNamedSecurityInfo(source, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	first, err := createPrivateWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer first.close()
	second, err := createPrivateWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer second.close()
	a, err := first.executable(t.Context(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := second.executable(t.Context(), source, "")
	if err != nil {
		t.Fatal(err)
	}
	if a == b || first.state == second.state {
		t.Fatal("apps share their installation or profile")
	}
	if err := os.WriteFile(a, []byte("app update"), 0600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{source: "version one", b: "version one"} {
		if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
			t.Fatal("private update changed another installation", path, err)
		}
	}
	currentACL, err := windows.GetNamedSecurityInfo(source, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil || currentACL.String() != originalACL.String() {
		t.Fatal("private copy changed source ACL", err)
	}
}

func TestPrivateScriptCancellationOwnsDescendants(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	m := NewManager()
	defer m.Close()
	m.Register("cancel-script", "cancel script")
	value, err := m.Do(t.Context(), "cancel-script", Request{Action: "launch", Path: fixture, Ready: "id:101"})
	if err != nil {
		t.Fatal(err)
	}
	app := value.(map[string]any)["instance"].(Instance)
	d := m.owners["cancel-script"].instances[app.ID].desktop
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan any, 1)
	failure := make(chan error, 1)
	command := `start "" /b "` + filepath.Join(d.isolation.code, app.Name) + `" --delayed-proof=child-late.txt & powershell.exe -NoProfile -NonInteractive -Command Start-Sleep 10`
	go func() {
		value, err := m.Do(ctx, "cancel-script", Request{Action: "exec", App: app.ID, Shell: "cmd", Text: command})
		if err != nil {
			failure <- err
		} else {
			result <- value
		}
	}()
	active := func() uint32 {
		var accounting struct {
			Times                                 [4]int64
			PageFaults, Total, Active, Terminated uint32
		}
		if err := windows.QueryInformationJobObject(d.job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil); err != nil {
			t.Fatal(err)
		}
		return accounting.Active
	}
	deadline := time.Now().Add(4 * time.Second)
	for active() < 4 && time.Now().Before(deadline) {
		select {
		case err := <-failure:
			t.Fatal(err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if active() < 4 {
		count := active()
		for _, path := range mustScriptOutputPaths(t, app.DataDir) {
			raw, _ := os.ReadFile(path)
			t.Logf("script startup: %s", raw)
		}
		cancel()
		select {
		case value := <-result:
			t.Fatalf("script did not create both descendants (active=%d): %v", count, value)
		case err := <-failure:
			t.Fatal(err)
		case <-time.After(2 * time.Second):
			t.Fatal("script did not create both descendants or stop")
		}
	}
	// App controls stay responsive while the independent script is sleeping.
	readCtx, readCancel := context.WithTimeout(t.Context(), 2*time.Second)
	_, readErr := m.Do(readCtx, "cancel-script", Request{Action: "read", App: app.ID, Target: "id:101"})
	readCancel()
	if readErr != nil {
		t.Fatal("script blocked app controls", readErr)
	}
	cancel()
	select {
	case value := <-result:
		if value.(map[string]any)["error"] == nil {
			t.Fatal("cancelled script reported success")
		}
	case err := <-failure:
		t.Fatal(err)
	case <-time.After(3 * time.Second):
		t.Fatal("script cancellation did not return")
	}
	deadline = time.Now().Add(2 * time.Second)
	for active() > 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if active() != 1 {
		t.Fatal("script descendants survived cancellation or the main app was killed")
	}
	if _, err := os.Stat(filepath.Join(app.DataDir, "child-late.txt")); !os.IsNotExist(err) {
		t.Fatal("cancelled child wrote its delayed output", err)
	}
}

func mustScriptOutputPaths(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, ".script-output-*"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}
