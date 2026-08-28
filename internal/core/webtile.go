package core

import (
	"context"
	"fmt"
	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/tiling"
	"image/color"
)

const BrowserAgent = "browser"

func (s *Session) BrowserSpec(address string) Spec {
	if address == "" {
		address = s.Cfg.Browser.Home
	}
	return Spec{Kind: KindBrowser, Label: BrowserAgent, Icon: "◍", URL: browse.Normalize(address)}
}
func (s *Session) OpenBrowser(address string, axis *tiling.Axis) (tiling.ID, error) {
	s.Sidebar = true
	s.SideTab = SideBrowser
	s.Relayout()
	p := s.Focused()
	if p == nil || !p.Running() {
		return 0, fmt.Errorf("start an agent before opening its browser tab")
	}
	s.BrowserOwner = p.Owner()
	if address == "" {
		for _, t := range s.Browser.Tabs() {
			if t.Owner == p.Owner() && t.Open {
				return p.ID, nil
			}
		}
	}
	spec := s.BrowserSpec(address)
	if spec.URL == "" {
		spec.URL = "about:blank"
	}
	owner := p.Owner()
	go func() {
		s.Browser.Do(context.Background(), owner, browse.Request{Action: "open", URL: spec.URL})
		s.notifier.Wakeup()
	}()
	return p.ID, nil
}
func (s *Session) OpenBrowserAt(address string, target tiling.ID, dir tiling.Dir) (tiling.ID, error) {
	if s.Pane(target) != nil {
		s.SetFocus(target)
	}
	return s.OpenBrowser(address, nil)
}
func (s *Session) browserAccent() color.Color {
	if c, ok := s.Cfg.Browser.Accent(); ok {
		return c
	}
	return s.Cfg.Theme.Accent
}
func (s *Session) Navigate(id tiling.ID, input string) {
	if p := s.Pane(id); p != nil {
		owner := p.Owner()
		go func() {
			s.Browser.Do(context.Background(), owner, browse.Request{Action: "navigate", URL: browse.Normalize(input)})
			s.notifier.Wakeup()
		}()
	}
}
func (s *Session) Browse(id tiling.ID, command string) {
	if p := s.Pane(id); p != nil {
		owner := p.Owner()
		go func() {
			s.Browser.Do(context.Background(), owner, browse.Request{Action: command})
			s.notifier.Wakeup()
		}()
	}
}
func (s *Session) PageInfo(id tiling.ID, url, title string, loading bool) {}
