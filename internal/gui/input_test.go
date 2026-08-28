package gui

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Rias216/feather/internal/core"
)

// The window frontend rebuilds key events from a browser's KeyboardEvent. They
// have to come out shaped exactly like the ones a terminal produces, because
// from there on both modes run the same keymap and the same emulator — so these
// tests pin the shape rather than the plumbing.

func TestPrintableKeysCarryTheirText(t *testing.T) {
	key, ok := toKey(inbound{Key: "a"})
	if !ok {
		t.Fatal("a plain letter should translate")
	}
	if key.Code != 'a' || key.Text != "a" || key.Mod != 0 {
		t.Errorf("got %+v, want code 'a' text \"a\" and no modifiers", key)
	}
	if got := uv.Key(key).String(); got != "a" {
		t.Errorf("String() = %q, want \"a\"", got)
	}
}

func TestShiftedLettersKeepBothCases(t *testing.T) {
	key, _ := toKey(inbound{Key: "H", Shift: true})
	if key.Code != 'h' {
		t.Errorf("code is %q, want the unshifted letter", key.Code)
	}
	if key.ShiftedCode != 'H' || key.Text != "H" {
		t.Errorf("got %+v, want the shifted letter kept", key)
	}
	// The leader keymap reads the printed form, so shift+h has to arrive as "H".
	if got := uv.Key(key).String(); got != "H" {
		t.Errorf("String() = %q, want \"H\"", got)
	}
}

func TestControlChordsAreCommandsNotText(t *testing.T) {
	key, _ := toKey(inbound{Key: "b", Ctrl: true})
	if key.Text != "" {
		t.Errorf("a control chord should carry no text, got %q", key.Text)
	}
	// This is the default leader; if it stops matching, nothing else works.
	if !uv.Key(key).MatchString("ctrl+b") {
		t.Errorf("%+v does not match ctrl+b", key)
	}
	if got := uv.Key(key).String(); got != "ctrl+b" {
		t.Errorf("String() = %q, want \"ctrl+b\"", got)
	}
}

func TestNamedKeysBecomeTheirCanonicalNames(t *testing.T) {
	cases := map[string]string{
		"Enter":      "enter",
		"Tab":        "tab",
		"Escape":     "esc",
		"Backspace":  "backspace",
		"ArrowUp":    "up",
		"ArrowDown":  "down",
		"ArrowLeft":  "left",
		"ArrowRight": "right",
		"PageUp":     "pgup",
		"Home":       "home",
		"Delete":     "delete",
		" ":          "space",
		"F5":         "f5",
	}
	for browser, want := range cases {
		key, ok := toKey(inbound{Key: browser})
		if !ok {
			t.Errorf("%q should translate", browser)
			continue
		}
		if got := uv.Key(key).String(); got != want {
			t.Errorf("%q became %q, want %q", browser, got, want)
		}
	}
}

func TestModifierKeysAloneAreIgnored(t *testing.T) {
	// "Shift" and friends arrive as their own keydown events and mean nothing
	// on their own; a multi-rune name is never a character to type.
	for _, key := range []string{"", "Shift", "Control", "Unidentified"} {
		if _, ok := toKey(inbound{Key: key}); ok {
			t.Errorf("%q should not translate to a keypress", key)
		}
	}
}

func TestTranslatedKeysDriveTheLeaderKeymap(t *testing.T) {
	// Every command the help overlay promises has to survive the round trip
	// from a browser key name into the session's keymap.
	cases := []struct {
		msg  inbound
		want string
	}{
		{inbound{Key: "z"}, "z"},
		{inbound{Key: "\\"}, `\`},
		{inbound{Key: "-"}, "-"},
		{inbound{Key: "?", Shift: true}, "?"},
		{inbound{Key: "1"}, "1"},
		{inbound{Key: "Tab"}, "tab"},
		{inbound{Key: "Enter"}, "enter"},
		{inbound{Key: " "}, "space"},
		{inbound{Key: "M", Shift: true}, "M"},
	}
	for _, c := range cases {
		key, ok := toKey(c.msg)
		if !ok {
			t.Errorf("%+v did not translate", c.msg)
			continue
		}
		if got := uv.Key(key).String(); got != c.want {
			t.Errorf("%+v became %q, want %q", c.msg, got, c.want)
		}
	}
}

func TestMouseTranslation(t *testing.T) {
	down, ok := toMouse(inbound{Kind: "down", X: 4, Y: 9, Button: 0})
	if !ok {
		t.Fatal("a click should translate")
	}
	click, isClick := down.(uv.MouseClickEvent)
	if !isClick {
		t.Fatalf("got %T, want a click", down)
	}
	if click.X != 4 || click.Y != 9 || click.Button != uv.MouseLeft {
		t.Errorf("click = %+v, want left button at 4,9", click)
	}

	up, _ := toMouse(inbound{Kind: "up", Button: 2})
	if release, isRelease := up.(uv.MouseReleaseEvent); !isRelease || release.Button != uv.MouseRight {
		t.Errorf("release = %#v, want a right-button release", up)
	}

	// The wheel's direction is what decides which way the pane scrolls.
	upWheel, _ := toMouse(inbound{Kind: "wheel", Wheel: -1})
	downWheel, _ := toMouse(inbound{Kind: "wheel", Wheel: 1})
	if w, okw := upWheel.(uv.MouseWheelEvent); !okw || w.Button != uv.MouseWheelUp {
		t.Errorf("negative delta = %#v, want wheel up", upWheel)
	}
	if w, okw := downWheel.(uv.MouseWheelEvent); !okw || w.Button != uv.MouseWheelDown {
		t.Errorf("positive delta = %#v, want wheel down", downWheel)
	}

	if _, okBad := toMouse(inbound{Kind: "nonsense"}); okBad {
		t.Error("an unknown kind should not translate")
	}
}

func TestMouseCarriesModifiers(t *testing.T) {
	// Shift is how you reach past a program that has grabbed the mouse, so it
	// has to survive the trip.
	ev, _ := toMouse(inbound{Kind: "down", Shift: true, Ctrl: true})
	m := ev.Mouse()
	if !m.Mod.Contains(uv.ModShift) || !m.Mod.Contains(uv.ModCtrl) {
		t.Errorf("modifiers = %v, want shift and ctrl", m.Mod)
	}
}

func TestModeNamesCoverEveryMode(t *testing.T) {
	// The page switches on these strings; an unnamed mode would silently render
	// as a normal status bar.
	seen := map[string]bool{}
	for _, mode := range []core.Mode{
		core.ModeNormal, core.ModeLeader, core.ModeScroll,
		core.ModePalette, core.ModePrompt, core.ModeHelp,
	} {
		name := modeName(mode)
		if name == "" {
			t.Errorf("mode %v has no name", mode)
		}
		if seen[name] {
			t.Errorf("two modes share the name %q", name)
		}
		seen[name] = true
	}
}
