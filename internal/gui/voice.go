package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
	"github.com/Rias216/feather/internal/voice"
)

func voiceInfo(cfg *config.Config) voiceInfoOut {
	info := voiceInfoOut{Controller: "Built-in commands", Speech: "Windows speech", Model: cfg.Voice.Model, Config: config.Path()}
	if runtime.GOOS != "windows" {
		info.Speech = "Configure a speech adapter"
	}
	if len(cfg.Voice.Controller) > 0 {
		info.Controller = cfg.Voice.Controller[0]
	}
	if len(cfg.Voice.SpeechCommand) > 0 {
		info.Speech = cfg.Voice.SpeechCommand[0]
	}
	return info
}

type voiceBridge struct {
	mu             sync.Mutex // shutdown can run on the window thread
	speechCancel   context.CancelFunc
	planCancel     context.CancelFunc
	speechEpoch    uint64 // below: session goroutine only
	planEpoch      uint64
	busy           bool
	literalResults map[string]string // completed request IDs: delivery is never replayed
}

func (b *bridge) stopVoice() {
	b.voice.mu.Lock()
	defer b.voice.mu.Unlock()
	if b.voice.speechCancel != nil {
		b.voice.speechCancel()
	}
	if b.voice.planCancel != nil {
		b.voice.planCancel()
	}
}
func (b *bridge) voiceEvent(id, kind, text, err string) {
	b.emit("feather:voice", map[string]any{"requestId": id, "type": kind, "text": text, "error": err})
}
func (b *bridge) voiceContext() voice.Workspace {
	w := voice.Workspace{Active: b.sessions.Index() + 1}
	for _, a := range b.session().Cfg.Agents {
		w.Agents = append(w.Agents, a.Name)
	}
	for _, s := range b.sessions.All() {
		item := voice.Session{Name: s.Name, Directory: s.Workspace().Path, Focus: int(s.Focus)}
		for _, id := range s.Order() {
			if p := s.Pane(id); p != nil {
				item.Panes = append(item.Panes, voice.Pane{ID: int(id), Generation: p.Generation, Name: p.Spec.Label, Marked: p.Marked, Running: p.Running()})
			}
		}
		w.Sessions = append(w.Sessions, item)
	}
	return w
}
func (b *bridge) applyVoice(msg inbound) {
	if msg.RequestID == "" || len(msg.RequestID) > 128 {
		return
	}
	// Literal delivery has no provider round trip. Validate and apply on the
	// session thread, preserving phrase order and acknowledging the exact text.
	// In particular Enter never re-pastes an already inserted dictation draft.
	if msg.Do == "dictate" || msg.Do == "prompt" || msg.Do == "enter" {
		b.deliverVoice(msg)
		return
	}
	switch msg.Do {
	case "stop", "cancel":
		b.voice.mu.Lock()
		if msg.Do == "stop" {
			if b.voice.speechCancel != nil {
				b.voice.speechCancel()
			}
			b.voice.speechEpoch++
		}
		if b.voice.planCancel != nil {
			b.voice.planCancel()
		}
		b.voice.planEpoch++
		b.voice.busy = false
		b.voice.mu.Unlock()
		b.voiceEvent(msg.RequestID, "stopped", "", "")
	case "listen":
		b.voice.mu.Lock()
		if b.voice.speechCancel != nil {
			b.voice.speechCancel()
		}
		ctx, cancel := context.WithCancel(context.Background())
		b.voice.speechCancel = cancel
		b.voice.speechEpoch++
		epoch := b.voice.speechEpoch
		b.voice.mu.Unlock()
		cfg := b.session().Cfg.Voice
		b.voiceEvent(msg.RequestID, "starting", "", "")
		go func() {
			defer cancel()
			emit := func(event voice.SpeechEvent) {
				select {
				case b.commands <- func() {
					if b.voice.speechEpoch == epoch {
						b.voiceEvent(msg.RequestID, event.Type, event.Text, "")
					}
				}:
				case <-ctx.Done():
				}
			}
			err := voice.Listen(ctx, cfg, emit)
			select {
			case b.commands <- func() {
				if b.voice.speechEpoch == epoch {
					b.voiceEvent(msg.RequestID, "stopped", "", fmtError(err))
				}
			}:
			case <-ctx.Done():
			}
		}()
	case "run":
		if b.voice.busy {
			b.voiceEvent(msg.RequestID, "result", "", "another voice command is still running")
			return
		}
		if strings.TrimSpace(msg.Text) == "" {
			b.voiceEvent(msg.RequestID, "result", "", "transcript is empty")
			return
		}
		w := b.voiceContext()
		cfg := b.session().Cfg.Voice
		identities := append([]*core.Session(nil), b.sessions.All()...)
		b.voice.mu.Lock()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		deadline, _ := ctx.Deadline()
		b.voice.planCancel = cancel
		b.voice.planEpoch++
		epoch := b.voice.planEpoch
		b.voice.busy = true
		b.voice.mu.Unlock()
		b.voiceEvent(msg.RequestID, "working", "", "")
		go func() {
			defer cancel()
			var plan voice.Plan
			var err error
			plan, err = voice.Interpret(ctx, cfg, msg.Text, w)
			if err == nil {
				err = voice.Validate(plan, w)
			}
			select {
			case b.commands <- func() {
				if b.voice.planEpoch != epoch {
					return
				}
				b.voice.busy = false
				if err == nil && time.Now().After(deadline) {
					err = context.DeadlineExceeded
				}
				if err == nil && (!sameVoiceContext(w, b.voiceContext()) || !reflect.DeepEqual(identities, b.sessions.All())) {
					err = fmt.Errorf("workspace targets changed while interpreting; run the command again")
				}
				if err == nil {
					err = b.executeVoice(plan)
				}
				b.voiceEvent(msg.RequestID, "result", msg.Text, fmtError(err))
			}:
			case <-ctx.Done():
				// Timeout is a result too; don't leave the UI in a busy state.
				select {
				case b.commands <- func() {
					if b.voice.planEpoch == epoch {
						b.voice.busy = false
						b.voiceEvent(msg.RequestID, "result", "", ctx.Err().Error())
					}
				}:
				case <-time.After(time.Second):
				}
			}
		}()
	}
}

func (b *bridge) deliverVoice(msg inbound) {
	if previous, ok := b.voice.literalResults[msg.RequestID]; ok {
		b.voiceEvent(msg.RequestID, "result", msg.Text, previous)
		return
	}
	var err error
	p := b.session().Pane(tiling.ID(msg.ID))
	switch {
	case b.voice.busy:
		err = fmt.Errorf("a command is still running; wait before sending dictation")
	case p == nil || p.Owner() != msg.Owner:
		err = fmt.Errorf("dictation target changed; use the focused pane to select it again")
	case !p.Running() || p.Spec.Kind == core.KindBrowser:
		err = fmt.Errorf("dictation needs a running terminal pane")
	case msg.Do == "enter":
		p.SendText("\r")
	default:
		plan := voice.Plan{Actions: []voice.Action{{Kind: msg.Do, Pane: msg.ID, Text: msg.Text}}}
		if err = voice.Validate(plan, b.voiceContext()); err == nil {
			err = b.executeVoice(plan)
		}
	}
	if b.voice.literalResults == nil {
		b.voice.literalResults = make(map[string]string)
	}
	if len(b.voice.literalResults) >= 128 {
		for id := range b.voice.literalResults {
			delete(b.voice.literalResults, id)
			break
		}
	}
	b.voice.literalResults[msg.RequestID] = fmtError(err)
	b.voiceEvent(msg.RequestID, "result", msg.Text, fmtError(err))
}
func sameVoiceContext(a, b voice.Workspace) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func (b *bridge) executeVoice(plan voice.Plan) error {
	for i, a := range plan.Actions {
		if err := b.executeVoiceAction(a); err != nil {
			return fmt.Errorf("stopped at action %d (%s); %d completed: %w", i+1, a.Kind, i, err)
		}
	}
	return nil
}
func (b *bridge) executeVoiceAction(a voice.Action) error {
	s := b.session()
	s.Dirty = true
	p := s.Focused()
	if a.Pane != 0 {
		p = s.Pane(tiling.ID(a.Pane))
	}
	switch a.Kind {
	case "session_select":
		b.sessions.Select(a.Session - 1)
	case "session_new":
		b.sessions.New()
		if a.Text != "" {
			b.sessions.Rename(b.sessions.Index(), a.Text)
		}
	case "session_rename":
		b.sessions.Rename(b.sessions.Index(), a.Text)
	case "session_close":
		b.sessions.Close(b.sessions.Index())
	case "focus":
		s.SetFocus(tiling.ID(a.Pane))
		s.Relayout()
	case "launch":
		_, err := s.OpenAgent(a.Value, nil)
		return err
	case "prompt", "dictate":
		targets := []*core.Pane{p}
		if a.Value == "marked" {
			targets = nil
			for _, pane := range s.Panes {
				if pane.Marked {
					targets = append(targets, pane)
				}
			}
		}
		if len(targets) == 0 {
			return fmt.Errorf("no prompt targets")
		}
		for _, pane := range targets {
			if pane == nil || !pane.Running() {
				return fmt.Errorf("prompt target has exited")
			}
		}
		for _, pane := range targets {
			if a.Kind == "prompt" {
				pane.Submit(a.Text)
			} else {
				pane.Paste(a.Text)
			}
		}
	case "key":
		if p == nil || !p.Running() {
			return fmt.Errorf("target has exited")
		}
		msg := inbound{Key: a.Value}
		if a.Value == "ctrl+c" {
			msg.Key = "c"
			msg.Ctrl = true
		}
		keys := map[string]string{"enter": "Enter", "escape": "Escape", "tab": "Tab", "up": "ArrowUp", "down": "ArrowDown", "left": "ArrowLeft", "right": "ArrowRight", "backspace": "Backspace"}
		if key, ok := keys[a.Value]; ok {
			msg.Key = key
		}
		if key, ok := toKey(msg); ok {
			p.SendKey(key)
		}
	case "restart":
		return s.Restart(s.Focus)
	case "split":
		axis := core.Beside
		if a.Value == "below" {
			axis = core.Below
		}
		if p == nil {
			return fmt.Errorf("no focused pane")
		}
		_, err := s.SplitFocused(axis)
		return err
	case "layout":
		layout, _ := tiling.ParseLayout(a.Value)
		s.Root = tiling.FromPreset(s.Order(), layout)
		s.LayoutHint = &layout
		s.Zoom = false
		s.Relayout()
	case "sidebar":
		if a.Value == "hide" {
			s.Sidebar = false
		} else {
			s.Sidebar = true
			if a.Value != "show" {
				s.SideTab = core.ParseSideTab(a.Value)
			}
		}
		s.Relayout()
	case "directory":
		return s.SetDirectory(a.Text)
	case "browser":
		_, err := s.OpenBrowser(a.Text, nil)
		return err
	case "scroll":
		if p == nil {
			return fmt.Errorf("no focused pane")
		}
		switch a.Value {
		case "up":
			p.ScrollBy(10)
		case "down":
			p.ScrollBy(-10)
		case "bottom":
			p.SetScroll(0)
		}
	default:
		kinds := map[string]core.ActionKind{"mark": core.ActMark, "mark_all": core.ActMarkAll, "close": core.ActClose, "zoom": core.ActZoom, "rotate": core.ActRotate, "balance": core.ActBalance, "help": core.ActHelp, "palette": core.ActPalette, "quit": core.ActQuit}
		kind, ok := kinds[a.Kind]
		if !ok {
			return fmt.Errorf("unsupported action %q", a.Kind)
		}
		s.Act(core.Action{Kind: kind})
	}
	return nil
}
