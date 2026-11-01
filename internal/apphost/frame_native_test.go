package apphost

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestNativeFrameResultPreservesWorkerReply(t *testing.T) {
	for _, payload := range []string{
		`{"data":"data:image/jpeg;base64,pixels","width":640,"height":480,"nativeWidth":1920,"nativeHeight":1440,"revision":"r1","captureMs":12.34}`,
		`{"width":640,"height":480,"nativeWidth":1920,"nativeHeight":1440,"revision":"r1","unchanged":true,"captureMs":4.2}`,
		`{"data":"data:image/png;base64,patch","width":640,"height":480,"nativeWidth":1920,"nativeHeight":1440,"revision":"r2","captureMs":5,"workMs":1.5,"patch":{"x":12,"y":20,"width":30,"height":10,"baseRevision":"r1"}}`,
	} {
		var reply map[string]any
		var want FrameResult
		if err := json.Unmarshal([]byte(payload), &reply); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(payload), &want); err != nil {
			t.Fatal(err)
		}
		if got := nativeFrameResult(reply); !reflect.DeepEqual(*got, want) {
			t.Fatalf("worker frame = %+v, want %+v", *got, want)
		}
	}
}

var benchmarkNativeFrame *FrameResult

// Isolate the removed conversion cost, not capture or end-to-end latency.
func BenchmarkNativeFrameResult(b *testing.B) {
	reply := map[string]any{"data": "data:image/jpeg;base64," + strings.Repeat("A", 256<<10), "width": float64(1280), "height": float64(720), "nativeWidth": float64(1920), "nativeHeight": float64(1080), "revision": "r1", "captureMs": 30.0}
	b.Run("json-round-trip", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			raw, err := json.Marshal(reply)
			if err != nil {
				b.Fatal(err)
			}
			frame := new(FrameResult)
			if err := json.Unmarshal(raw, frame); err != nil {
				b.Fatal(err)
			}
			benchmarkNativeFrame = frame
		}
	})
	b.Run("direct", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			benchmarkNativeFrame = nativeFrameResult(reply)
		}
	})
}
