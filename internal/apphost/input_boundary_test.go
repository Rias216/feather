package apphost

import (
	"os"
	"strings"
	"testing"
)

// Input tests run while people use their computer. Alongside live pointer and
// app-outcome checks, prohibit the APIs that can move/type on the input desktop.
func TestAppLabHasNoGlobalInputAPIs(t *testing.T) {
	for _, path := range []string{"win32_windows.go", "pointer_windows.go", "desktop_windows.go", "native_host.cs"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"SetCursorPos", "SetPhysicalCursorPos", "SendInput", "mouse_event", "keybd_event", "SwitchDesktop"} {
			text := string(raw)
			if strings.Contains(text, `NewProc("`+name+`")`) || strings.Contains(text, "extern bool "+name+"(") || strings.Contains(text, "extern void "+name+"(") || strings.Contains(text, "extern uint "+name+"(") || strings.Contains(text, `EntryPoint="`+name+`"`) {
				t.Errorf("%s binds prohibited global-input API %s", path, name)
			}
		}
	}
}
