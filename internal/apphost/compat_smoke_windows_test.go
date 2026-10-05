//go:build windows

package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regression for Chrome's blank offscreen body: require DOM accessibility,
// actual page pixels and a typed value, rather than merely a rendered toolbar.
func TestNativeChromeOffscreenPage(t *testing.T) {
	if os.Getenv("FEATHER_COMPAT_SMOKE") != "1" {
		t.Skip("set FEATHER_COMPAT_SMOKE=1 for installed-app compatibility checks")
	}
	chrome := filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe")
	if _, err := os.Stat(chrome); err != nil {
		t.Skip("Chrome is not installed")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<title>Feather capture fixture</title><h1>Offscreen page rendered</h1><label>Fixture message<input aria-label="Fixture message" value="ready"></label><div style="background:#00aa33;height:300px"></div>`))
	}))
	defer server.Close()
	m := NewManager()
	defer m.Close()
	m.Register("chrome-compat", "tester")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	res, err := m.Do(ctx, "chrome-compat", Request{Action: "launch", Path: chrome, Args: []string{"--user-data-dir=" + t.TempDir(), "--no-first-run", "--no-default-browser-check", "about:blank"}})
	if err != nil {
		t.Fatal(err)
	}
	inst := res.(Instance)
	do := func(req Request) any {
		t.Helper()
		req.App = inst.ID
		res, err := m.Do(ctx, "chrome-compat", req)
		if err != nil {
			t.Fatalf("%s: %v", req.Action, err)
		}
		return res
	}
	do(Request{Action: "wait", ElementID: "Address and search bar", TimeoutMs: 5000})
	do(Request{Action: "type", ElementID: "Address and search bar", Text: server.URL})
	do(Request{Action: "key", ElementID: "Address and search bar", Key: "Enter"})
	do(Request{Action: "wait", ElementID: "Offscreen page rendered", TimeoutMs: 10000})
	inspection := do(Request{Action: "inspect", MaxElements: 1000}).(map[string]any)
	var input UIElement
	for _, e := range inspection["elements"].([]UIElement) {
		if e.Type == "Edit" && e.Name == "Fixture message" {
			input = e
		}
	}
	if input.Ref == "" {
		t.Fatal("Chrome page controls are missing while offscreen")
	}
	do(Request{Action: "type", Ref: input.Ref, Text: "Zażółć 世界"})
	if value := do(Request{Action: "get", Ref: input.Ref}).(map[string]any)["value"]; value != "Zażółć 世界" {
		t.Fatalf("Chrome input readback: %v", value)
	}
	frame := do(Request{Action: "frame"}).(*FrameResult)
	raw, err := base64.StdEncoding.DecodeString(strings.SplitN(frame.Data, ",", 2)[1])
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	green := 0
	for y := 100; y < img.Bounds().Dy(); y += 10 {
		for x := 0; x < img.Bounds().Dx(); x += 10 {
			r, g, b, _ := img.At(x, y).RGBA()
			if g > r+10000 && g > b+10000 {
				green++
			}
		}
	}
	if green < 100 {
		t.Fatalf("Chrome preview omitted the page body: %d green samples", green)
	}
	t.Logf("Chrome offscreen page: %d controls, %d rendered body samples", inspection["marks"], green)
}
