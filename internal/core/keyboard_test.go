package core

import (
	"io"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
)

func TestPaneKeyboardBytes(t *testing.T) {
	cases := []struct {
		name string
		key  uv.KeyPressEvent
		want string
	}{
		{"enter", uv.KeyPressEvent{Code: uv.KeyEnter}, "\r"},
		{"space", uv.KeyPressEvent{Code: ' ', Text: " "}, " "},
		{"shift enter", uv.KeyPressEvent{Code: uv.KeyEnter, Mod: uv.ModShift}, "\x1b[13;2u"},
		{"ctrl enter", uv.KeyPressEvent{Code: uv.KeyEnter, Mod: uv.ModCtrl}, "\x1b[13;5u"},
		{"alt enter", uv.KeyPressEvent{Code: uv.KeyEnter, Mod: uv.ModAlt}, "\x1b\r"},
		{"tab", uv.KeyPressEvent{Code: uv.KeyTab}, "\t"},
		{"shift tab", uv.KeyPressEvent{Code: uv.KeyTab, Mod: uv.ModShift}, "\x1b[Z"},
		{"ctrl tab", uv.KeyPressEvent{Code: uv.KeyTab, Mod: uv.ModCtrl}, "\t"},
		{"backspace", uv.KeyPressEvent{Code: uv.KeyBackspace}, "\x7f"},
		{"ctrl backspace", uv.KeyPressEvent{Code: uv.KeyBackspace, Mod: uv.ModCtrl}, "\x08"},
		{"up", uv.KeyPressEvent{Code: uv.KeyUp}, "\x1b[A"},
		{"ctrl left", uv.KeyPressEvent{Code: uv.KeyLeft, Mod: uv.ModCtrl}, "\x1b[1;5D"},
		{"alt right", uv.KeyPressEvent{Code: uv.KeyRight, Mod: uv.ModAlt}, "\x1b[1;3C"},
		{"shift up", uv.KeyPressEvent{Code: uv.KeyUp, Mod: uv.ModShift}, "\x1b[1;2A"},
		{"ctrl shift home", uv.KeyPressEvent{Code: uv.KeyHome, Mod: uv.ModCtrl | uv.ModShift}, "\x1b[1;6H"},
		{"ctrl delete", uv.KeyPressEvent{Code: uv.KeyDelete, Mod: uv.ModCtrl}, "\x1b[3;5~"},
		{"shift page down", uv.KeyPressEvent{Code: uv.KeyPgDown, Mod: uv.ModShift}, "\x1b[6;2~"},
		{"f2", uv.KeyPressEvent{Code: uv.KeyF2}, "\x1bOQ"},
		{"shift f2", uv.KeyPressEvent{Code: uv.KeyF2, Mod: uv.ModShift}, "\x1b[1;2Q"},
		{"ctrl f5", uv.KeyPressEvent{Code: uv.KeyF5, Mod: uv.ModCtrl}, "\x1b[15;5~"},
		{"ctrl c", uv.KeyPressEvent{Code: 'c', Mod: uv.ModCtrl}, "\x03"},
		{"ctrl d", uv.KeyPressEvent{Code: 'd', Mod: uv.ModCtrl}, "\x04"},
		{"ctrl u", uv.KeyPressEvent{Code: 'u', Mod: uv.ModCtrl}, "\x15"},
		{"alt f", uv.KeyPressEvent{Code: 'f', Mod: uv.ModAlt}, "\x1bf"},
		{"alt shift f", uv.KeyPressEvent{Code: 'f', ShiftedCode: 'F', Mod: uv.ModAlt | uv.ModShift}, "\x1bF"},
		{"shift text", uv.KeyPressEvent{Code: 'h', ShiftedCode: 'H', Text: "H", Mod: uv.ModShift}, "H"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			emu := vt.NewEmulator(80, 24)
			read := make(chan string, 1)
			go func() { data, _ := io.ReadAll(emu); read <- string(data) }()
			p := &Pane{emu: emu}
			p.SendKey(tc.key)
			emu.Close()
			if got := <-read; got != tc.want {
				t.Fatalf("input bytes = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPaneUnmodifiedKeysKeepApplicationCursorMode(t *testing.T) {
	emu := vt.NewEmulator(80, 24)
	emu.Write([]byte("\x1b[?1h"))
	read := make(chan string, 1)
	go func() { data, _ := io.ReadAll(emu); read <- string(data) }()
	p := &Pane{emu: emu}
	p.SendKey(uv.KeyPressEvent{Code: uv.KeyUp})
	p.SendKey(uv.KeyPressEvent{Code: uv.KeyLeft, Mod: uv.ModCtrl})
	emu.Close()
	if got, want := <-read, "\x1bOA\x1b[1;5D"; got != want {
		t.Fatalf("input bytes = %q, want %q", got, want)
	}
}
