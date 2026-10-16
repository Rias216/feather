package browse

import "testing"

// NewSession constructs the browser manager before the GUI creates its window.
func BenchmarkNewManager(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		m := NewManager()
		m.Close()
	}
}
