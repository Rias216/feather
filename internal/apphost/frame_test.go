package apphost

import (
	"testing"
)

func framePixels(width, height int) []byte {
	pixels := make([]byte, width*height*4)
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = byte(i), byte(i/width), 128, 255
	}
	return pixels
}

func TestFrameRevisionBelongsToCaller(t *testing.T) {
	var encoder frameEncoder
	pixels := framePixels(64, 48)
	first, err := encoder.encode(pixels, 64, 48, 70, 32, "")
	if err != nil || first.Data == "" || first.Revision == "" || first.Width != 32 || first.Height != 24 || first.NativeWidth != 64 || first.NativeHeight != 48 {
		t.Fatalf("first frame = %+v, error = %v", first, err)
	}
	unchanged, err := encoder.encode(pixels, 64, 48, 70, 32, first.Revision)
	if err != nil || !unchanged.Unchanged || unchanged.Data != "" {
		t.Fatalf("known frame = %+v, error = %v", unchanged, err)
	}
	// Another viewer (or screenshot) must receive pixels even if the GUI already did.
	other, err := encoder.encode(pixels, 64, 48, 70, 32, "")
	if err != nil || other.Data != first.Data || other.Unchanged {
		t.Fatalf("new caller did not receive full frame: %+v, %v", other, err)
	}
	pixels[0] ^= 255
	changed, err := encoder.encode(pixels, 64, 48, 70, 32, first.Revision)
	if err != nil || changed.Unchanged || changed.Data == "" || changed.Revision == first.Revision {
		t.Fatalf("pixel change was lost: %+v, %v", changed, err)
	}
	for _, options := range [][2]int{{80, 32}, {70, 16}} {
		frame, err := encoder.encode(pixels, 64, 48, options[0], options[1], changed.Revision)
		if err != nil || frame.Unchanged || frame.Data == "" || frame.Revision == changed.Revision {
			t.Fatalf("changed encoding options did not refresh: %+v, %v", frame, err)
		}
	}
}

func BenchmarkFrameEncoding(b *testing.B) {
	pixels := framePixels(1024, 768)
	for _, reuse := range []bool{false, true} {
		name := "full"
		if reuse {
			name = "idle"
		}
		b.Run(name, func(b *testing.B) {
			var encoder frameEncoder
			first, err := encoder.encode(pixels, 1024, 768, 70, 640, "")
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if !reuse {
					encoder.last = nil
				}
				if _, err := encoder.encode(pixels, 1024, 768, 70, 640, first.Revision); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
