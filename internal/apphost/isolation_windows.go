//go:build windows

package apphost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var squirrelVersionDirectory = regexp.MustCompile(`^app-[0-9]+\.[0-9]+\.[0-9]+$`)

const attributeHandleList = 0x00020002

type privateWorkspace struct {
	root, state, code string
	shared            string // session files; profiles and installations remain per app
	persistent        bool
	chromium          bool
	data              *os.Root // pinned before the app can replace directories
	once              sync.Once
}

func desktopIsolation(d *privateDesktop) *Isolation {
	if d != nil && d.isolation != nil {
		return &Isolation{Boundary: "private-desktop", Backend: "windows-private-desktop", HostFiles: true, Network: true, Clipboard: d.session || d.parent != nil || d.isolation.chromium}
	}
	return &Isolation{Boundary: "user", Backend: "windows-desktop", HostFiles: true, Network: true, Clipboard: true}
}

func desktopDataDir(d *privateDesktop) string {
	if d != nil && d.parent != nil {
		return desktopDataDir(d.parent)
	}
	if d != nil && d.isolation != nil {
		return d.isolation.state
	}
	return ""
}

func desktopFiles(d *privateDesktop) *os.Root {
	if d != nil && d.parent != nil {
		return desktopFiles(d.parent)
	}
	if d != nil && d.isolation != nil {
		return d.isolation.data
	}
	return nil
}

func execIsolationPath(path string) (string, error) {
	resolved, err := exec.LookPath(path)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

func (c *privateWorkspace) launchArgs(path string, args []string) ([]string, error) {
	if !isChromiumApp(path) {
		return args, nil
	}
	c.chromium = true
	for _, arg := range args {
		if arg == "--user-data-dir" || strings.HasPrefix(arg, "--user-data-dir=") {
			return nil, errors.New("isolated Chromium uses its private app profile; remove --user-data-dir; host profiles cannot be shared with App Lab")
		}
	}
	profile := filepath.Join(c.state, "Chromium")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return nil, err
	}
	defaults := []string{"--user-data-dir=" + profile, "--no-stdio-init"}
	switch strings.ToLower(filepath.Base(path)) {
	case "discord.exe", "discordcanary.exe", "discordptb.exe":
		defaults = append(defaults, "--multi-instance")
	}
	return append(defaults, args...), nil
}

func createPrivateWorkspace() (*privateWorkspace, error) {
	return createPrivateWorkspaceAt("")
}

func createPrivateWorkspaceAt(storage string) (*privateWorkspace, error) {
	c := &privateWorkspace{}
	var err error
	if storage == "" {
		c.root, err = os.MkdirTemp("", "feather-isolated-")
	} else {
		c.root, c.persistent = storage, true
		err = os.MkdirAll(c.root, 0o700)
	}
	if err != nil {
		return nil, fmt.Errorf("prepare private app storage: %w", err)
	}
	c.state = filepath.Join(c.root, "data")
	if err = c.protect(c.root); err == nil {
		err = os.MkdirAll(c.state, 0o700)
	}
	if err != nil {
		c.close()
		return nil, err
	}
	for _, dir := range []string{"Temp", "AppData/Local", "AppData/Roaming", "Profile", "Profile/Desktop", "Profile/Documents", "Profile/Downloads", "Profile/Pictures", "Profile/Music", "Profile/Videos"} {
		if err = os.MkdirAll(filepath.Join(c.state, dir), 0o700); err != nil {
			c.close()
			return nil, err
		}
	}
	c.data, err = os.OpenRoot(c.state)
	if err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

func (c *privateWorkspace) protect(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	// Protect only new scratch storage from other users. Apps keep the current
	// user's normal permissions; this is not an AppContainer security boundary.
	// Medium integrity also lets ordinary Windows GUI processes initialize.
	sddl := fmt.Sprintf("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;%s)S:(ML;OICI;NW;;;ME)", user.User.Sid.String())
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	sacl, _, err := sd.SACL()
	if err != nil {
		return err
	}
	err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION|windows.LABEL_SECURITY_INFORMATION, nil, nil, dacl, sacl)
	runtime.KeepAlive(sd)
	if err != nil {
		return fmt.Errorf("protect isolated storage %s: %w", filepath.Base(path), err)
	}
	return nil
}

func (c *privateWorkspace) close() {
	if c == nil {
		return
	}
	c.once.Do(func() {
		if c.data != nil {
			_ = c.data.Close()
		}
		if c.root != "" && !c.persistent {
			// Windows can retain image mappings briefly after the owned job
			// exits. Retry that cleanup instead of leaving a disposable profile
			// behind after the first transient sharing violation.
			deadline := time.Now().Add(time.Second)
			for {
				err := os.RemoveAll(c.root)
				if err == nil || time.Now().After(deadline) {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
		}
	})
}

func isolationSafePath(path string) error {
	for current := filepath.Clean(path); ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil {
			return err
		}
		name, err := windows.UTF16PtrFromString(current)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(name)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("isolation staging refuses links or reparse points: %s", current)
		}
		if parent := filepath.Dir(current); parent == current {
			return nil
		}
	}
}

func openIsolationSource(source string) (*os.File, error) {
	source, err := filepath.Abs(source)
	if err != nil {
		return nil, err
	}
	if err := isolationSafePath(source); err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open application package file", Path: source, Err: err}
	}
	in := os.NewFile(uintptr(h), source)
	var fileInfo windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &fileInfo); err != nil {
		in.Close()
		return nil, err
	}
	if fileInfo.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		in.Close()
		return nil, errors.New("isolation input must be a regular file")
	}
	// Check the opened object, not just the preflight path: a sandbox can
	// replace an ancestor directory with a junction between those operations.
	final := make([]uint16, 32768)
	n, err := windows.GetFinalPathNameByHandle(h, &final[0], uint32(len(final)), 0)
	if err != nil || n >= uint32(len(final)) {
		in.Close()
		return nil, fmt.Errorf("resolve staged source handle: %v", err)
	}
	normalize := func(path string) string {
		if strings.HasPrefix(path, `\\?\UNC\`) {
			return `\\` + strings.TrimPrefix(path, `\\?\UNC\`)
		}
		return strings.TrimPrefix(path, `\\?\`)
	}
	if !strings.EqualFold(filepath.Clean(normalize(windows.UTF16ToString(final[:n]))), filepath.Clean(normalize(source))) {
		in.Close()
		return nil, errors.New("isolation source changed or resolves through a reparse point")
	}
	return in, nil
}

func copyIsolationFile(ctx context.Context, source, destination string, remaining *int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	in, err := openIsolationSource(source)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > *remaining {
		return errors.New("isolation package exceeds 512 MiB or contains a non-regular file")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, io.LimitReader(in, *remaining+1))
	closeErr := out.Close()
	*remaining -= n
	if copyErr != nil {
		return copyErr
	}
	if *remaining < 0 {
		return errors.New("isolation package exceeds 512 MiB")
	}
	return closeErr
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (c *privateWorkspace) executable(ctx context.Context, path, packageDir string) (string, error) {
	resolved, err := execIsolationPath(path)
	if err != nil {
		return "", err
	}
	if packageDir == "" {
		// Bundled desktop tools use the current immutable worker executable.
		// Keeping its hashed name in a mutable per-app installation would make
		// saved Files/editor windows depend on an obsolete Feather build.
		if host, hostErr := nativeHostExecutable(ctx); hostErr == nil && strings.EqualFold(host, resolved) {
			c.code = filepath.Dir(resolved)
			return resolved, nil
		}
		// Reuse installed system code without copying large runtimes or
		// changing their ACLs. User-installed packages get private copies.
		for _, base := range []string{os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
			if base != "" && pathWithin(base, resolved) {
				c.code = filepath.Dir(resolved)
				return resolved, nil
			}
		}
	}
	root := filepath.Dir(resolved)
	// Electron's executable cannot start without its adjacent ICU data, DLLs
	// and resources. A normal launch should stage that runtime as a package,
	// just as an explicit --package launch does, while keeping fresh app data.
	if packageDir == "" && chromiumRuntimeDirectory(root) {
		packageDir = root
	}
	if packageDir != "" {
		root, err = filepath.Abs(packageDir)
		if err != nil {
			return "", err
		}
	}
	if !pathWithin(root, resolved) {
		return "", errors.New("executable must be inside the explicit application package directory")
	}
	stage := filepath.Join(c.root, "app")
	if squirrelVersionDirectory.MatchString(filepath.Base(root)) {
		stage = filepath.Join(stage, filepath.Base(root))
	}
	if c.persistent {
		relative, _ := filepath.Rel(root, resolved)
		staged := filepath.Join(stage, relative)
		if info, statErr := os.Stat(staged); statErr == nil && !info.IsDir() {
			c.code = filepath.Dir(staged)
			return staged, nil
		}
	}
	// Publish only a complete installation. A cancelled/failed copy must never
	// leave an executable that a later resume mistakes for a usable package.
	staging, err := os.MkdirTemp(c.root, ".app-staging-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	remaining := int64(512 << 20)
	if packageDir == "" {
		err = copyIsolationFile(ctx, resolved, filepath.Join(staging, filepath.Base(resolved)), &remaining)
	} else {
		count := 0
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := isolationSafePath(path); err != nil {
				return err
			}
			count++
			if count > 10000 {
				return errors.New("isolation package exceeds 10000 entries")
			}
			if entry.IsDir() {
				return nil
			}
			// Installed applications can leave open diagnostic logs beside their
			// modules. They are host runtime data, not application dependencies.
			// Never copy them into a new isolated application's code package.
			if strings.EqualFold(filepath.Ext(entry.Name()), ".log") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			return copyIsolationFile(ctx, path, filepath.Join(staging, rel), &remaining)
		})
	}
	if err != nil {
		return "", fmt.Errorf("stage isolated app: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(stage), 0o700); err != nil {
		return "", err
	}
	// Only an incomplete legacy staging directory can exist here: a valid
	// retained executable was returned above before starting a replacement.
	if err := os.RemoveAll(stage); err != nil {
		return "", err
	}
	if err := os.Rename(staging, stage); err != nil {
		return "", fmt.Errorf("publish isolated app: %w", err)
	}
	rel, _ := filepath.Rel(root, resolved)
	path = filepath.Join(stage, rel)
	c.code = filepath.Dir(path)
	return path, nil
}

func (c *privateWorkspace) environment() ([]uint16, error) {
	root := os.Getenv("SystemRoot")
	state := c.state
	env := map[string]string{
		"SystemRoot": root, "WINDIR": root,
		"SystemDrive": filepath.VolumeName(root),
		"PATH":        c.code + ";" + filepath.Join(root, "System32") + ";" + root + ";" + filepath.Join(root, "System32", "WindowsPowerShell", "v1.0"),
		"TEMP":        filepath.Join(state, "Temp"), "TMP": filepath.Join(state, "Temp"),
		"USERPROFILE":      filepath.Join(state, "Profile"),
		"LOCALAPPDATA":     filepath.Join(state, "AppData", "Local"),
		"APPDATA":          filepath.Join(state, "AppData", "Roaming"),
		"HOMEDRIVE":        filepath.VolumeName(state),
		"HOMEPATH":         strings.TrimPrefix(filepath.Join(state, "Profile"), filepath.VolumeName(state)),
		"COMSPEC":          filepath.Join(root, "System32", "cmd.exe"),
		"FEATHER_APP_DATA": state,
	}
	if c.shared != "" {
		env["FEATHER_APP_DATA"] = c.shared
	}
	if c.chromium {
		// Discord supports this explicit root; changing APPDATA alone does not
		// redirect Windows known-folder APIs. Its stack-dumping setting also avoids
		// sharing Crashpad's global named-pipe server with the desktop installation.
		env["DISCORD_USER_DATA_DIR"] = filepath.Join(state, "AppData", "Roaming")
		env["ELECTRON_ENABLE_STACK_DUMPING"] = "true"
		env["RUST_BACKTRACE"] = "1"
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var block []uint16
	for _, key := range keys {
		entry, err := windows.UTF16FromString(key + "=" + env[key])
		if err != nil {
			return nil, err
		}
		block = append(block, entry...)
	}
	return append(block, 0), nil
}

func (c *privateWorkspace) start(path string, args []string, desktop string, job windows.Handle) (windows.ProcessInformation, error) {
	return c.startProcess(path, args, desktop, []windows.Handle{job}, 0, 0)
}

func (c *privateWorkspace) startProcess(path string, args []string, desktop string, jobs []windows.Handle, output, input windows.Handle) (windows.ProcessInformation, error) {
	var process windows.ProcessInformation
	if len(jobs) == 0 {
		return process, errors.New("private apps require an owning process job")
	}
	count := uint32(1)
	if output != 0 {
		count++
	}
	attributes, err := windows.NewProcThreadAttributeList(count)
	if err != nil {
		return process, err
	}
	defer attributes.Delete()
	mitigation := uint64(1) << 32 // disable legacy AppInit/global-hook extension points
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_MITIGATION_POLICY, unsafe.Pointer(&mitigation), unsafe.Sizeof(mitigation)); err != nil {
		return process, err
	}
	startup := windows.StartupInfoEx{StartupInfo: windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfoEx{}))}, ProcThreadAttributeList: attributes.List()}
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW | windows.EXTENDED_STARTUPINFO_PRESENT)
	var inherited []windows.Handle
	if output != 0 {
		inherited = []windows.Handle{input, output}
		if err := attributes.Update(attributeHandleList, unsafe.Pointer(&inherited[0]), uintptr(len(inherited))*unsafe.Sizeof(inherited[0])); err != nil {
			return process, fmt.Errorf("restrict inherited script handles: %w", err)
		}
		startup.Flags |= windows.STARTF_USESTDHANDLES
		startup.StdInput, startup.StdOutput, startup.StdErr = input, output, output
	}
	startup.Desktop, err = windows.UTF16PtrFromString(desktop)
	if err != nil {
		return process, err
	}
	command := syscall.EscapeArg(path)
	if strings.EqualFold(filepath.Base(path), "cmd.exe") && len(args) == 4 && args[0] == "/d" && args[1] == "/s" && args[2] == "/c" {
		// CMD parses the /c tail itself; CommandLineToArgvW backslash escaping
		// changes quoted paths inside scripts. Preserve the requested tail.
		command += ` /d /s /c "` + args[3] + `"`
	} else {
		for _, arg := range args {
			command += " " + syscall.EscapeArg(arg)
		}
	}
	line, err := windows.UTF16PtrFromString(command)
	if err != nil {
		return process, err
	}
	exe, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return process, err
	}
	workingDirectory := c.state
	if c.shared != "" {
		workingDirectory = c.shared
	}
	dir, _ := windows.UTF16PtrFromString(workingDirectory)
	env, err := c.environment()
	if err != nil {
		return process, err
	}
	err = windows.CreateProcess(exe, line, nil, nil, output != 0, flags, &env[0], dir, (*windows.StartupInfo)(unsafe.Pointer(&startup)), &process)
	runtime.KeepAlive(jobs)
	runtime.KeepAlive(mitigation)
	runtime.KeepAlive(env)
	runtime.KeepAlive(inherited)
	if err != nil {
		return process, fmt.Errorf("create private app: %w", err)
	}
	err = verifyPrivateProcess(process.Process)
	for _, job := range jobs {
		if err != nil {
			break
		}
		err = windows.AssignProcessToJobObject(job, process.Process)
	}
	if err == nil {
		_, err = windows.ResumeThread(process.Thread)
	}
	if err != nil {
		windows.TerminateProcess(process.Process, 1)
		windows.CloseHandle(process.Thread)
		windows.CloseHandle(process.Process)
		return windows.ProcessInformation{}, fmt.Errorf("verify/resume private app: %w", err)
	}
	return process, nil
}

func verifyPrivateProcess(process windows.Handle) error {
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	actual, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	expected, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	if !windows.EqualSid(actual.User.Sid, expected.User.Sid) {
		return errors.New("private app belongs to a different Windows user")
	}
	return nil
}
