//go:build windows

package apphost

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func BenchmarkPrivateWorkspacePreparation(b *testing.B) {
	for b.Loop() {
		c, err := createPrivateWorkspace()
		if err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		c.close()
		b.StartTimer()
	}
}

func BenchmarkAppLabIsolationLaunch(b *testing.B) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		b.Skip("requires App Lab fixture")
	}
	for _, mode := range []string{"isolated"} {
		b.Run(mode, func(b *testing.B) {
			var memory uint64
			for b.Loop() {
				_, desktop, _, err := startHostedAppWithPackage(b.Context(), fixture, nil, mode, "")
				if err != nil {
					b.Fatal(err)
				}
				deadline := time.Now().Add(5 * time.Second)
				var hwnd nativeHandle
				for hwnd == 0 && time.Now().Before(deadline) {
					hwnd, _, _ = desktop.findWindow()
					if hwnd == 0 {
						time.Sleep(5 * time.Millisecond)
					}
				}
				if hwnd == 0 {
					desktop.close()
					b.Fatal("fixture did not create a window")
				}
				b.StopTimer()
				process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, uint32(windowPID(hwnd)))
				if err == nil {
					var counters struct {
						Size, Faults                                                                                                uint32
						PeakWorkingSet, WorkingSet, PagePoolPeak, PagePool, NonPagedPeak, NonPaged, Pagefile, PeakPagefile, Private uintptr
					}
					counters.Size = uint32(unsafe.Sizeof(counters))
					if ok, _, _ := windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo").Call(uintptr(process), uintptr(unsafe.Pointer(&counters)), uintptr(counters.Size)); ok != 0 {
						memory += uint64(counters.Private)
					}
					windows.CloseHandle(process)
				}
				desktop.close()
				b.StartTimer()
			}
			b.ReportMetric(float64(memory)/float64(b.N)/(1<<20), "app-private-MiB")
		})
	}
}

func BenchmarkAppLabCheckedFlow(b *testing.B) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		b.Skip("requires App Lab fixture/native worker")
	}
	for _, settle := range []bool{true, false} {
		name := "current"
		if settle {
			name = "former-settle-after-check"
		}
		b.Run(name, func(b *testing.B) {
			m := NewManager()
			defer m.Close()
			m.Register("benchmark", "benchmark")
			value, err := m.Do(b.Context(), "benchmark", Request{Action: "launch", Path: fixture, Ready: "id:101"})
			if err != nil {
				b.Fatal(err)
			}
			app := value.(map[string]any)["instance"].(Instance).ID
			index := 0
			b.ResetTimer()
			for b.Loop() {
				index++
				text := fmt.Sprintf("proof %d", index)
				value, err := m.Do(b.Context(), "benchmark", Request{Action: "flow", App: app, Observe: true, Overview: true, Steps: []Request{{Action: "fill", Target: "id:101", Text: text}, {Action: "invoke", Target: "Apply", Via: "input"}, {Action: "expect", Target: "id:104", Text: fmt.Sprintf("Applied %d: %s", index, text)}}})
				if err != nil || value.(map[string]any)["status"] != "complete" {
					b.Fatal("flow failed", value, err)
				}
				if settle {
					if _, err := m.observeSettled(context.Background(), "benchmark", Request{Action: "snapshot", App: app, Overview: true}); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
