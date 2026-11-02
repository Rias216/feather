//go:build windows

package apphost

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

type previewMeasurement struct {
	Name          string  `json:"name"`
	Frames        int     `json:"frames"`
	Changed       int     `json:"changed"`
	Patches       int     `json:"patches"`
	FPS           float64 `json:"captureFps"`
	ChangedFPS    float64 `json:"changedFps"`
	MedianMs      float64 `json:"medianMs"`
	P95Ms         float64 `json:"p95Ms"`
	NativeMs      float64 `json:"nativeMs"`
	WorkMs        float64 `json:"workMs"`
	RenderMs      float64 `json:"renderMs"`
	ResizeMs      float64 `json:"resizeMs"`
	CompareMs     float64 `json:"compareMs"`
	EncodeMs      float64 `json:"encodeMs"`
	BytesPerFrame int     `json:"bytesPerFrame"`
}

// An explicit performance run measures the real private-desktop capture path,
// including worker IPC and registry work. It uses elapsed time, rather than
// counting requests as frames: unchanged images do not count as changed FPS.
func TestPreviewPerformance(t *testing.T) {
	if os.Getenv("FEATHER_APP_PERF") != "1" {
		t.Skip("set FEATHER_APP_PERF=1 and FEATHER_APP_INTEGRATION=1 for preview measurements")
	}
	m, _, ctx := integrationManager(t)
	if worker := os.Getenv("FEATHER_APP_PERF_WORKER"); worker != "" {
		t.Setenv("FEATHER_NATIVE_HOST", worker)
	}
	source, err := filepath.Abs(filepath.Join("testdata", "performance_app.cs"))
	if err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(t.TempDir(), "performance.exe")
	csc := filepath.Join(os.Getenv("WINDIR"), "Microsoft.NET", "Framework64", "v4.0.30319", "csc.exe")
	cmd := exec.Command(csc, "/nologo", "/target:winexe", "/out:"+executable, "/r:System.Windows.Forms.dll", "/r:System.Drawing.dll", source)
	cmd.SysProcAttr = execHideWindow()
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile performance fixture: %v\n%s", err, output)
	}
	var measurements []previewMeasurement
	for _, desktopMode := range []bool{false, true} {
		for _, outputWidth := range []int{800, 1600} {
			name := "app"
			if desktopMode {
				name = "desktop"
			}
			name += "-" + strconv.Itoa(outputWidth)
			if filter := os.Getenv("FEATHER_APP_PERF_CASE"); filter != "" && !strings.Contains(name, filter) {
				continue
			}
			var desktop Instance
			if desktopMode {
				desktop = integrationAction(t, m, ctx, Request{Action: "desktop", Width: 1600, Height: 1000}).(Instance)
			}
			app := integrationAction(t, m, ctx, Request{Action: "launch", Path: executable, Desktop: desktop.ID}).(Instance)
			target := app.ID
			if desktopMode {
				target = desktop.ID
			}
			measurement := measurePreview(t, m, ctx, name, target, outputWidth)
			measurements = append(measurements, measurement)
			integrationAction(t, m, ctx, Request{Action: "force-close", App: target, Confirm: true})
		}
	}
	for _, candidate := range []string{filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"), filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe")} {
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		html := `<style>body{margin:0;background:#171b23;color:#ccd5e0;font:18px sans-serif}h1{padding:24px}div{height:90px;margin:12px 32px;background:#263044;border-radius:10px}span{display:block;position:relative;top:15px;width:60px;height:60px;border-radius:50%;background:#62b9d1;animation:move 2s ease-in-out infinite alternate}@keyframes move{from{left:20px}to{left:80%}}</style><h1>Chromium preview animation</h1><div><span></span></div><div><span></span></div><div><span></span></div><div><span></span></div>`
		for _, desktopMode := range []bool{false, true} {
			var desktop Instance
			name := "chromium-app"
			if desktopMode {
				name = "chromium-desktop"
			}
			if filter := os.Getenv("FEATHER_APP_PERF_CASE"); filter != "" && !strings.Contains(name, filter) {
				continue
			}
			if desktopMode {
				desktop = integrationAction(t, m, ctx, Request{Action: "desktop", Width: 1600, Height: 1000}).(Instance)
			}
			app := integrationAction(t, m, ctx, Request{Action: "launch", Desktop: desktop.ID, Path: candidate, Args: []string{"--no-first-run", "--no-default-browser-check", "--window-size=1280,800", "data:text/html," + url.PathEscape(html)}, TimeoutMs: 30000}).(Instance)
			target := app.ID
			if desktopMode {
				target = desktop.ID
			}
			measurements = append(measurements, measurePreview(t, m, ctx, name, target, 800))
			integrationAction(t, m, ctx, Request{Action: "force-close", App: target, Confirm: true})
		}
		break
	}
	raw, err := json.MarshalIndent(measurements, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(raw))
	if output := os.Getenv("FEATHER_APP_PERF_OUTPUT"); output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(output, append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func measurePreview(t *testing.T, m *Manager, ctx context.Context, name, id string, width int) previewMeasurement {
	t.Helper()
	req := Request{Action: "frame", App: id, Quality: 94, MaxWidth: width, Patches: true}
	for i := 0; i < 5; i++ {
		req.Revision = integrationAction(t, m, ctx, req).(*FrameResult).Revision
	}
	var samples []float64
	var result previewMeasurement
	var native, work float64
	var bytes int
	result.Name = name
	start := time.Now()
	for time.Since(start) < 2*time.Second {
		frameStart := time.Now()
		frame := integrationAction(t, m, ctx, req).(*FrameResult)
		samples = append(samples, float64(time.Since(frameStart).Microseconds())/1000)
		req.Revision = frame.Revision
		result.Frames++
		if !frame.Unchanged {
			result.Changed++
		}
		if frame.Patch != nil {
			result.Patches++
		}
		native += frame.CaptureMs
		work += frame.WorkMs
		result.RenderMs += frame.RenderMs
		result.ResizeMs += frame.ResizeMs
		result.CompareMs += frame.CompareMs
		result.EncodeMs += frame.EncodeMs
		bytes += len(frame.Data)
	}
	seconds := time.Since(start).Seconds()
	sort.Float64s(samples)
	result.FPS = float64(result.Frames) / seconds
	result.ChangedFPS = float64(result.Changed) / seconds
	result.MedianMs = samples[len(samples)/2]
	result.P95Ms = samples[min(len(samples)-1, len(samples)*95/100)]
	result.NativeMs = native / float64(result.Frames)
	result.WorkMs = work / float64(result.Frames)
	result.RenderMs /= float64(result.Frames)
	result.ResizeMs /= float64(result.Frames)
	result.CompareMs /= float64(result.Frames)
	result.EncodeMs /= float64(result.Frames)
	result.BytesPerFrame = bytes / result.Frames
	if result.Changed == 0 {
		t.Errorf("%s: animated fixture produced no changed images; fast capture alone does not prove rendering works", name)
	}
	t.Logf("%s: changed %.1f fps, capture %.1f fps, p50 %.1f ms, p95 %.1f ms, native %.1f ms (work %.1f), %d bytes/frame", name, result.ChangedFPS, result.FPS, result.MedianMs, result.P95Ms, result.NativeMs, result.WorkMs, result.BytesPerFrame)
	t.Logf("stages: render %.2f, resize %.2f, compare %.2f, encode %.2f ms", result.RenderMs, result.ResizeMs, result.CompareMs, result.EncodeMs)
	return result
}
