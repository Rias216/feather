//go:build windows

package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The shell never receives an owner token or launches an untracked process.
// Its inherited stdout carries bounded requests to its own manager; replies
// use WM_COPYDATA on the owned shell, never the user's input desktop.
func shellReply(hwnd uintptr, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	text, err := windows.UTF16FromString(string(data))
	if err != nil {
		return err
	}
	packet := struct {
		Tag  uintptr
		Size uint32
		Data *uint16
	}{Tag: 0x46454154, Size: uint32(len(text) * 2), Data: &text[0]}
	if result, ok := sendTimeout(hwnd, 0x004a, 0, uintptr(unsafe.Pointer(&packet)), 1000); !ok || result != 1 {
		return fmt.Errorf("desktop shell did not accept the message")
	}
	return nil
}

type shellApp struct {
	Name string   `json:"name"`
	Path string   `json:"path"`
	Args []string `json:"args,omitempty"`
}

func shellCatalog(saved []SavedApp) []shellApp {
	root := os.Getenv("WINDIR")
	candidates := []shellApp{
		{Name: "Notepad", Path: filepath.Join(root, "System32", "notepad.exe")},
		{Name: "Paint", Path: filepath.Join(root, "System32", "mspaint.exe")},
	}
	for _, dir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		if dir == "" {
			continue
		}
		candidates = append(candidates,
			shellApp{Name: "Chrome", Path: filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe")},
			shellApp{Name: "Edge", Path: filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe")})
	}
	for _, app := range saved {
		// Built-in Files and Text editor have permanent launcher entries.
		if len(app.Args) > 0 && (app.Args[0] == "--files" || app.Args[0] == "--editor") {
			continue
		}
		candidates = append(candidates, shellApp{Name: strings.TrimSuffix(filepath.Base(app.Path), filepath.Ext(app.Path)), Path: app.Path, Args: app.Args})
	}
	seen := map[string]bool{}
	apps := []shellApp{}
	remaining := 48 << 10 // leave room inside the shell's bounded JSON message
	for _, app := range candidates {
		key := strings.ToLower(app.Path) + "\x00" + strings.Join(app.Args, "\x00")
		if seen[key] {
			continue
		}
		if info, err := os.Stat(app.Path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		encoded, err := json.Marshal(app)
		if err != nil || len(encoded) > remaining {
			continue
		}
		apps = append(apps, app)
		remaining -= len(encoded) + 1
		seen[key] = true
	}
	return apps
}

func refreshDesktopShell(inst *instanceInternal) {
	inst.saved.mu.Lock()
	apps := append([]SavedApp(nil), inst.saved.meta.Apps...)
	inst.saved.mu.Unlock()
	inst.targetMu.RLock()
	defer inst.targetMu.RUnlock()
	if !inst.retired.Load() && isWindowAlive(inst.targetHWND, inst.PID) {
		_ = shellReply(inst.HWND, map[string]any{"kind": "catalog", "apps": shellCatalog(apps)})
	}
}

func (m *Manager) serveDesktopShell(o *owner, inst *instanceInternal) {
	go func() {
		reply := func(value any) {
			inst.targetMu.RLock()
			defer inst.targetMu.RUnlock()
			if !inst.retired.Load() && isWindowAlive(inst.targetHWND, inst.PID) {
				_ = shellReply(inst.HWND, value)
			}
		}
		refreshDesktopShell(inst)
		for {
			select {
			case <-o.ctx.Done():
				return
			case <-inst.desktop.trace.done:
				return
			case raw := <-inst.desktop.trace.commands:
				var command struct {
					Action string   `json:"action"`
					Path   string   `json:"path"`
					Args   []string `json:"args"`
				}
				if err := json.Unmarshal(raw, &command); err != nil {
					reply(map[string]any{"kind": "result", "error": "Invalid launch request"})
					continue
				}
				o.mu.Lock()
				open := o.instances[inst.ID] == inst && !inst.Closing && !inst.retired.Load()
				o.mu.Unlock()
				if !open {
					return
				}
				ctx, cancel := context.WithTimeout(o.ctx, 45*time.Second)
				path, args := command.Path, command.Args
				var err error
				switch command.Action {
				case "files", "editor":
					path = "feather:" + command.Action
					args = []string{}
					if command.Path != "" {
						args = append(args, command.Path)
					}
				case "launch":
					if path == "" || !strings.EqualFold(filepath.Ext(path), ".exe") {
						err = fmt.Errorf("choose a Windows executable (.exe)")
					}
				default:
					err = fmt.Errorf("unknown desktop command")
				}
				if err == nil {
					_, err = m.launch(ctx, o, o.id, Request{Action: "launch", Desktop: inst.ID, Path: path, Args: args})
				}
				cancel()
				message := ""
				if err != nil {
					message = err.Error()
				}
				reply(map[string]any{"kind": "result", "error": message})
			}
		}
	}()
}

func desktopShellWindowCommand(shell, window uintptr, command uintptr) error {
	if command == 1 || command >= 3 && command <= 5 || command == 9 {
		if value, ok := desktopSurfaces.Load(shell); ok {
			value.(*privateDesktop).raiseWindow(window)
		}
	}
	if _, ok := sendTimeout(shell, 0x8017, window, command, 1500); !ok {
		return fmt.Errorf("desktop window command timed out")
	}
	return nil
}

func desktopShortcut(hwnd uintptr, combo string) (bool, error) {
	if _, ok := desktopSurfaces.Load(hwnd); !ok {
		return false, nil
	}
	modifiers, key := parseKeyCombo(combo)
	var ctrl, shift, alt, win bool
	for _, modifier := range modifiers {
		switch modifier {
		case 0x10:
			shift = true
		case 0x11:
			ctrl = true
		case 0x12:
			alt = true
		case 0x5b:
			win = true
		}
	}
	var command uintptr
	switch {
	case alt && !ctrl && !win && key == 9:
		command = 1 // switch forward/backward without global Alt+Tab
		if shift {
			command = 2
		}
	case win && !ctrl && !alt:
		switch key {
		case 'D':
			command = 3
		case 'E':
			command = 4
		case 'R':
			command = 5
		case 0x25:
			command = 6
		case 0x27:
			command = 7
		case 0x26:
			command = 8
		case 0x28:
			command = 9
		case 'M':
			command = 10
			if shift {
				command = 11
			}
		}
	case ctrl && !shift && !alt && !win && key == 0x1b:
		command = 12
	case alt && !ctrl && !shift && !win && key == 0x73:
		command = 13 // close the selected window or its modal, never the desktop
	}
	if command == 0 {
		if win {
			return true, fmt.Errorf("unsupported desktop shortcut %q", combo)
		}
		return false, nil
	}
	if _, ok := sendTimeout(hwnd, 0x8015, command, 0, 1500); !ok {
		return true, fmt.Errorf("desktop shortcut timed out")
	}
	return true, nil
}
