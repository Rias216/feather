package core

import (
	"fmt"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
)

// The VT library's legacy encoder drops most modified special keys. Supply
// their xterm modifier sequences here, leaving unmodified keys (and their
// application cursor/keypad modes) with the emulator. Modified Enter uses CSI u
// so a harness can distinguish a multiline shortcut from submitting a prompt.
func modifiedKeySequence(key uv.KeyPressEvent) (string, bool) {
	if key.Mod == 0 || key.Mod & ^(uv.ModShift|uv.ModAlt|uv.ModCtrl) != 0 {
		return "", false
	}
	modifier := 1
	if key.Mod&uv.ModShift != 0 {
		modifier += 1
	}
	if key.Mod&uv.ModAlt != 0 {
		modifier += 2
	}
	if key.Mod&uv.ModCtrl != 0 {
		modifier += 4
	}
	var final byte
	switch key.Code {
	case uv.KeyUp:
		final = 'A'
	case uv.KeyDown:
		final = 'B'
	case uv.KeyRight:
		final = 'C'
	case uv.KeyLeft:
		final = 'D'
	case uv.KeyHome:
		final = 'H'
	case uv.KeyEnd:
		final = 'F'
	case uv.KeyF1:
		final = 'P'
	case uv.KeyF2:
		final = 'Q'
	case uv.KeyF3:
		final = 'R'
	case uv.KeyF4:
		final = 'S'
	}
	if final != 0 {
		return fmt.Sprintf("\x1b[1;%d%c", modifier, final), true
	}
	var number int
	switch key.Code {
	case uv.KeyInsert:
		number = 2
	case uv.KeyDelete:
		number = 3
	case uv.KeyPgUp:
		number = 5
	case uv.KeyPgDown:
		number = 6
	case uv.KeyF5:
		number = 15
	case uv.KeyF6:
		number = 17
	case uv.KeyF7:
		number = 18
	case uv.KeyF8:
		number = 19
	case uv.KeyF9:
		number = 20
	case uv.KeyF10:
		number = 21
	case uv.KeyF11:
		number = 23
	case uv.KeyF12:
		number = 24
	}
	if number != 0 {
		return fmt.Sprintf("\x1b[%d;%d~", number, modifier), true
	}
	prefix := ""
	if key.Mod&uv.ModAlt != 0 {
		prefix = "\x1b"
	}
	switch key.Code {
	case uv.KeyEnter:
		if key.Mod&(uv.ModShift|uv.ModCtrl) != 0 {
			return fmt.Sprintf("\x1b[13;%du", modifier), true
		}
	case uv.KeyTab:
		if key.Mod&uv.ModShift != 0 {
			return prefix + "\x1b[Z", true
		}
		return prefix + "\t", true
	case uv.KeyBackspace:
		if key.Mod&uv.ModCtrl != 0 {
			return prefix + "\x08", true
		}
		return prefix + "\x7f", true
	case uv.KeyEscape:
		return prefix + "\x1b", true
	}
	if key.Mod == uv.ModAlt|uv.ModShift && unicode.IsPrint(key.Code) {
		code := key.ShiftedCode
		if code == 0 {
			code = key.Code
		}
		return "\x1b" + string(code), true
	}
	return "", false
}
