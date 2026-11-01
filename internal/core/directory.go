package core

import (
	"fmt"
	"github.com/Rias216/feather/internal/apphost"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/tiling"
	uv "github.com/charmbracelet/ultraviolet"
	"os"
	"path/filepath"
	"strings"
)

func ResolveDirectory(base, input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		input = base
	}
	if input == "~" || strings.HasPrefix(input, "~/") || strings.HasPrefix(input, `~\`) {
		home, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		input = filepath.Join(home, strings.TrimLeft(input[1:], `/\`))
	}
	if !filepath.IsAbs(input) {
		input = filepath.Join(base, input)
	}
	p, e := filepath.Abs(input)
	if e != nil {
		return "", e
	}
	info, e := os.Stat(p)
	if e != nil {
		return "", fmt.Errorf("working directory: %w", e)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", p)
	}
	return filepath.Clean(p), nil
}
func (s *Session) validateSpec(spec Spec) (Spec, error) {
	if len(spec.Argv) == 0 {
		return spec, fmt.Errorf("no command to run")
	}
	binary, ok := config.Which(spec.Argv[0])
	if !ok {
		return spec, fmt.Errorf("%q is not on PATH", spec.Argv[0])
	}
	spec.Argv = append([]string(nil), spec.Argv...)
	spec.Argv[0] = binary
	dir, e := ResolveDirectory(s.cwd, spec.Dir)
	if e != nil {
		return spec, e
	}
	spec.Dir = dir
	return spec, nil
}
func (s *Session) spawn(o SpawnOptions) (*Pane, error) {
	spec, e := s.validateSpec(o.Spec)
	if e != nil {
		return nil, e
	}
	// A restart arrives with the pane's existing name and keeps it; anything
	// opening for the first time is given one here, so every route into a tile
	// — agent, preset, bare argv, drop — goes through the same naming.
	if spec.Name == "" {
		spec.Name = s.PaneName()
	}
	s.generation++
	o.Generation = s.generation
	o.Theme = &s.Cfg.Theme
	owner := fmt.Sprintf("%d:%d", o.ID, o.Generation)
	env := map[string]string{}
	for k, v := range spec.Env {
		if !strings.HasPrefix(strings.ToUpper(k), "FEATHER_BROWSER_") && !strings.HasPrefix(strings.ToUpper(k), "FEATHER_APP_") {
			env[k] = v
		}
	}
	connection := s.Browser.Register(owner, spec.Label)
	for k, v := range connection {
		if k == "PATH" {
			for old, val := range env {
				if strings.EqualFold(old, "PATH") {
					v = filepath.Dir(connection["FEATHER_BROWSER_HELPER"]) + string(os.PathListSeparator) + val
					delete(env, old)
				}
			}
		}
		env[k] = v
	}
	appConn := s.App.Register(owner, spec.Label)
	for k, v := range appConn {
		if k == "PATH" {
			for old, val := range env {
				if strings.EqualFold(old, "PATH") {
					v = filepath.Dir(appConn["FEATHER_APP_HELPER"]) + string(os.PathListSeparator) + val
					delete(env, old)
				}
			}
		}
		env[k] = v
	}
	o.OnExit = func() {
		s.Browser.Revoke(owner)
		s.App.Revoke(owner)
	}
	o.Spec = spec
	o.Spec.Env = env
	if argv, err := apphost.ConfigureAgentMCP(spec.Argv, env); err != nil {
		s.Say(Error, "App Lab MCP: %v", err)
	} else {
		o.Spec.Argv = argv
	}
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(spec.Argv[0])), filepath.Ext(spec.Argv[0]))
	if name == "claude" {
		instruction := "Feather provides an isolated sidebar browser and native app runner for this agent. Read FEATHER_BROWSER_GUIDE or run FEATHER_BROWSER_HELPER with browser --help. Run FEATHER_APP_HELPER with app --help. Connection credentials are inherited; never print or share them."
		o.Spec.Argv = append([]string(nil), spec.Argv...)
		found := false
		for i, arg := range o.Spec.Argv {
			if arg == "--append-system-prompt" && i+1 < len(o.Spec.Argv) {
				o.Spec.Argv[i+1] += "\n" + instruction
				found = true
				break
			}
		}
		if !found {
			o.Spec.Argv = append(o.Spec.Argv, "--append-system-prompt", instruction)
		}
	}
	p, e := Spawn(o)
	if e != nil {
		s.Browser.Revoke(owner)
		s.App.Revoke(owner)
		return nil, e
	}
	p.Spec = spec
	return p, nil
}
func (s *Session) Shutdown() { s.CloseAll(); s.Browser.Close(); s.App.Close() }
func (s *Session) SetDirectory(input string) error {
	dir, e := ResolveDirectory(s.cwd, input)
	if e != nil {
		return e
	}
	s.cwd = dir
	if s.sessions != nil {
		s.sessions.pruneRepoPolls()
	}
	s.Say(Info, "future launches: %s", dir)
	return nil
}
func (s *Session) RestartHere(id tiling.ID, input string, confirmed bool) error {
	dir, e := ResolveDirectory(s.cwd, input)
	if e != nil {
		return e
	}
	if !confirmed {
		return fmt.Errorf("confirmation required: restarting stops the current process")
	}
	return s.restart(id, dir)
}
func (s *Session) BeginDirectory(mode string) {
	s.DirectoryMode = mode
	s.DirectoryTarget = s.Focus
	s.DirectoryConfirm = false
	s.DirectoryValue = ""
	s.Editor = NewEditor()
	dir := s.cwd
	if mode == "restart" {
		if p := s.Focused(); p != nil {
			dir = p.WorkDir()
		}
	}
	for _, r := range dir {
		s.Editor.Insert(r)
	}
	s.Mode = ModePrompt
}
func (s *Session) keyDirectory(ev uv.KeyPressEvent) {
	key := uv.Key(ev).String()
	finish := func() { s.DirectoryMode = ""; s.DirectoryConfirm = false; s.Mode = ModeNormal; s.Editor = nil }
	if key == "esc" || key == "escape" || key == "ctrl+c" {
		finish()
		return
	}
	if s.DirectoryConfirm {
		if key == "y" || key == "Y" {
			e := s.RestartHere(s.DirectoryTarget, s.DirectoryValue, true)
			finish()
			if e != nil {
				s.Say(Error, "%v", e)
			}
		} else if key == "n" || key == "N" {
			finish()
		}
		return
	}
	if key == "enter" || key == "alt+enter" {
		dir, e := ResolveDirectory(s.cwd, s.Editor.Text)
		if e != nil {
			s.Say(Error, "%v", e)
			return
		}
		if s.DirectoryMode == "workspace" {
			e = s.SetDirectory(dir)
			finish()
			if e != nil {
				s.Say(Error, "%v", e)
			}
			return
		}
		p := s.Pane(s.DirectoryTarget)
		if p == nil {
			finish()
			return
		}
		spec := p.Spec
		spec.Dir = dir
		if _, e = s.validateSpec(spec); e != nil {
			s.Say(Error, "%v", e)
			return
		}
		s.DirectoryValue = dir
		s.DirectoryConfirm = true
		return
	}
	s.keyPrompt(ev)
}
