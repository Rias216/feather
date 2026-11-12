package apphost

import "strings"

func parseKeyCombo(combo string) ([]uintptr, uintptr) {
	parts := strings.Split(strings.ToLower(combo), "+")
	var modifiers []uintptr
	var key uintptr

	for i, part := range parts {
		part = strings.TrimSpace(part)
		if i < len(parts)-1 {
			switch part {
			case "ctrl", "control":
				modifiers = append(modifiers, 0x11)
			case "shift":
				modifiers = append(modifiers, 0x10)
			case "alt":
				modifiers = append(modifiers, 0x12)
			case "win", "windows", "meta":
				modifiers = append(modifiers, 0x5B)
			default:
				return nil, 0 // never turn a misspelled chord into another key
			}
		} else {
			switch part {
			case "enter", "return":
				key = 0x0D
			case "backspace":
				key = 0x08
			case "tab":
				key = 0x09
			case "escape", "esc":
				key = 0x1B
			case "space":
				key = 0x20
			case "delete":
				key = 0x2E
			case "left":
				key = 0x25
			case "up":
				key = 0x26
			case "right":
				key = 0x27
			case "down":
				key = 0x28
			case "home":
				key = 0x24
			case "end":
				key = 0x23
			case "pageup", "pgup":
				key = 0x21
			case "pagedown", "pgdn":
				key = 0x22
			case "insert", "ins":
				key = 0x2D
			case "f1":
				key = 0x70
			case "f2":
				key = 0x71
			case "f3":
				key = 0x72
			case "f4":
				key = 0x73
			case "f5":
				key = 0x74
			case "f6":
				key = 0x75
			case "f7":
				key = 0x76
			case "f8":
				key = 0x77
			case "f9":
				key = 0x78
			case "f10":
				key = 0x79
			case "f11":
				key = 0x7A
			case "f12":
				key = 0x7B
			default:
				// ASCII punctuation does not share its character code with the
				// Windows virtual key table (for example '[' is VK_LWIN).
				// Text belongs in type; only letters/digits map directly here.
				if len(part) == 1 && (part[0] >= 'a' && part[0] <= 'z' || part[0] >= '0' && part[0] <= '9') {
					key = uintptr(strings.ToUpper(part)[0])
				}
			}
		}
	}
	return modifiers, key
}
