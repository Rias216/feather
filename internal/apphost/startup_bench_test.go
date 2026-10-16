package apphost

import "testing"

// This is the app-control work performed by NewSession before gui.Run can
// create the window. Include Close so each iteration releases its resources.
func BenchmarkNewManager(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		m := NewManager()
		m.Close()
	}
}
