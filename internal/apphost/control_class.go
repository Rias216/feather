package apphost

import "strings"

// WinForms subclasses classic controls with names such as
// WindowsForms10.EDIT.app.0.141b42a_r6_ad1. Match that class shape,
// rather than treating any custom class containing "edit" as a native edit.
func nativeControlClass(name string) string {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "windowsforms10.") {
		if base, _, ok := strings.Cut(strings.TrimPrefix(name, "windowsforms10."), ".app."); ok {
			return base
		}
	}
	return name
}
