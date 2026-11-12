package apphost

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Each window gets its own MTA worker process. A blocked provider is killed at
// the request deadline, without blocking another app or replaying an action.
type uiaHost struct {
	hwnd   uintptr
	gate   chan struct{}
	cmd    *exec.Cmd
	stdin  *bufio.Writer
	stdout *bufio.Scanner
}

type hostKey struct {
	hwnd    uintptr
	purpose string
}

var workers = struct {
	sync.Mutex
	hosts map[hostKey]*uiaHost
}{hosts: make(map[hostKey]*uiaHost)}

// The worker is compiled and shipped alongside Feather. Automation never
// drops source or invokes a compiler/PowerShell at runtime.
func nativeHostExecutable(ctx context.Context) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	binary := os.Getenv("FEATHER_NATIVE_HOST")
	var directory string
	if binary == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		directory = filepath.Dir(exe)
	} else if info, err := os.Stat(binary); err == nil && info.IsDir() {
		directory = binary
	}
	if directory != "" {
		binary = filepath.Join(directory, "feather-native.exe")
		if raw, err := os.ReadFile(filepath.Join(directory, "feather-native.json")); err == nil {
			var manifest struct {
				Executable string `json:"executable"`
			}
			if err := json.Unmarshal(raw, &manifest); err != nil {
				return "", fmt.Errorf("invalid native worker manifest: %w", err)
			}
			if manifest.Executable == "" || filepath.Base(manifest.Executable) != manifest.Executable {
				return "", errors.New("invalid native worker filename")
			}
			binary = filepath.Join(directory, manifest.Executable)
		}
	}
	if _, err := os.Stat(binary); err != nil {
		return "", fmt.Errorf("native automation worker missing: build scripts/build-native.ps1 and ship its executable and manifest beside Feather: %w", err)
	}
	return binary, nil
}

type nativeError struct{ Code, Message string }

func (e *nativeError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("native application provider failed (%s); inspect again before continuing", e.Code)
}
func unsupportedPattern(err error) bool {
	var e *nativeError
	return errors.As(err, &e) && e.Code == "unsupported_pattern"
}
func hostFor(hwnd uintptr, purpose string) *uiaHost {
	key := hostKey{hwnd, purpose}
	workers.Lock()
	defer workers.Unlock()
	u := workers.hosts[key]
	if u == nil {
		u = &uiaHost{gate: make(chan struct{}, 1), hwnd: hwnd}
		workers.hosts[key] = u
	}
	return u
}
func releaseUIA(hwnd uintptr) {
	workers.Lock()
	var released []*uiaHost
	for key, u := range workers.hosts {
		if key.hwnd == hwnd {
			released = append(released, u)
			delete(workers.hosts, key)
		}
	}
	workers.Unlock()
	for _, u := range released {
		u.gate <- struct{}{}
		u.stop()
		<-u.gate
	}
}
func (u *uiaHost) stop() {
	if u.cmd != nil && u.cmd.Process != nil {
		_ = u.cmd.Process.Kill()
		_ = u.cmd.Wait()
	}
	u.cmd = nil
	u.stdin = nil
	u.stdout = nil
}

func releaseCapture(hwnd uintptr) {
	key := hostKey{hwnd, "capture"}
	workers.Lock()
	u := workers.hosts[key]
	delete(workers.hosts, key)
	workers.Unlock()
	if u != nil {
		u.gate <- struct{}{}
		u.stop()
		<-u.gate
	}
}
func (u *uiaHost) start(ctx context.Context) error {
	if u.cmd != nil {
		return nil
	}
	binary, err := nativeHostExecutable(ctx)
	if err != nil {
		return err
	}
	cmd := exec.Command(binary)
	if desktop := windowDesktopName(u.hwnd); desktop != "" {
		cmd.Args = append(cmd.Args, "--desktop", desktop)
	}
	configureNativeWorker(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	u.cmd = cmd
	u.stdin = bufio.NewWriter(in)
	u.stdout = bufio.NewScanner(out)
	// 4096² opaque PNG pixels plus base64/JSON fit below 96 MiB. Lossless
	// previews must not truncate a high-detail frame; only one is in flight.
	u.stdout.Buffer(make([]byte, 4096), 96<<20)
	return nil
}
func (u *uiaHost) call(ctx context.Context, line []byte) (map[string]any, error) {
	// Capture the pipes before starting the reader; timeout must never race a
	// reader dereferencing the next worker's stdout.
	writer, reader := u.stdin, u.stdout
	type result struct {
		data map[string]any
		err  error
	}
	done := make(chan result, 1)
	go func() {
		if _, err := writer.Write(append(line, '\n')); err != nil {
			done <- result{err: err}
			return
		}
		if err := writer.Flush(); err != nil {
			done <- result{err: err}
			return
		}
		if !reader.Scan() {
			err := reader.Err()
			if err == nil {
				err = io.EOF
			}
			done <- result{err: err}
			return
		}
		var res map[string]any
		err := json.Unmarshal(reader.Bytes(), &res)
		done <- result{data: res, err: err}
	}()
	select {
	case r := <-done:
		return r.data, r.err
	case <-ctx.Done():
		u.stop()
		<-done
		return nil, ctx.Err()
	}
}
func uiaCall(ctx context.Context, method string, payload map[string]any) (map[string]any, error) {
	budget := 10 * time.Second
	if method == "stroke" || method == "key" {
		budget = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	hwnd := uintptr(num(payload["hwnd"]))
	if hwnd == 0 {
		return nil, fmt.Errorf("app window unavailable")
	}
	purpose := "controls"
	if method == "capture" {
		purpose = "capture"
	}
	if method == "stroke" {
		purpose = "input"
	}
	u := hostFor(hwnd, purpose)
	select {
	case u.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-u.gate }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := u.start(ctx); err != nil {
		return nil, err
	}
	payload["method"] = method
	desktopPayload(hwnd, payload)
	line, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	res, err := u.call(ctx, line)
	if err != nil {
		u.stop()
		return nil, fmt.Errorf("native UIA %s failed; action was not replayed: %w", method, err)
	}
	if ok, _ := res["ok"].(bool); !ok {
		return res, &nativeError{Code: str(res["code"]), Message: str(res["error"])}
	}
	desktopFocusedWindow(hwnd, method, res)
	return res, nil
}
func num(v any) float64 {
	switch n := v.(type) {
	case uintptr:
		return float64(n)
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return 0
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func boolValue(v any) bool {
	b, _ := v.(bool)
	return b
}

// The worker response is already decoded. Copy only its metadata and retain
// the image string; encoding and decoding it again copies the entire preview.
func nativeFrameResult(res map[string]any) *FrameResult {
	frame := &FrameResult{
		Data:         str(res["data"]),
		Width:        int(num(res["width"])),
		Height:       int(num(res["height"])),
		NativeWidth:  int(num(res["nativeWidth"])),
		NativeHeight: int(num(res["nativeHeight"])),
		Revision:     str(res["revision"]),
		Unchanged:    boolValue(res["unchanged"]),
		CaptureMs:    num(res["captureMs"]),
		SourceMs:     num(res["sourceMs"]),
		SourceAgeMs:  num(res["sourceAgeMs"]),
		WorkMs:       num(res["workMs"]),
		RenderMs:     num(res["renderMs"]),
		ProviderMs:   num(res["providerMs"]),
		ShadowMs:     num(res["shadowMs"]),
		ResizeMs:     num(res["resizeMs"]),
		CompareMs:    num(res["compareMs"]),
		EncodeMs:     num(res["encodeMs"]),
	}
	if patch, ok := res["patch"].(map[string]any); ok {
		frame.Patch = &FramePatch{X: int(num(patch["x"])), Y: int(num(patch["y"])), Width: int(num(patch["width"])), Height: int(num(patch["height"])), BaseRevision: str(patch["baseRevision"])}
	}
	if atlas, ok := res["atlas"].(map[string]any); ok {
		frame.Atlas = &FrameAtlas{BaseRevision: str(atlas["baseRevision"])}
		if rects, ok := atlas["rects"].([]any); ok {
			for _, raw := range rects {
				if r, ok := raw.(map[string]any); ok {
					frame.Atlas.Rects = append(frame.Atlas.Rects, AtlasRect{X: int(num(r["x"])), Y: int(num(r["y"])), Width: int(num(r["width"])), Height: int(num(r["height"])), SourceX: int(num(r["sourceX"])), SourceY: int(num(r["sourceY"]))})
				}
			}
		}
	}
	return frame
}

func stringList(v any) []string {
	var out []string
	if list, ok := v.([]any); ok {
		for _, item := range list {
			out = append(out, str(item))
		}
	}
	return out
}

// uiaInspect returns the interactive control tree for hwnd via the persistent
// host. maxElements 0 uses the host default.
func uiaInspect(ctx context.Context, hwnd uintptr, pid, maxElements int) ([]UIElement, error) {
	elements, _, _, err := uiaInspectDetailed(ctx, hwnd, pid, maxElements)
	return elements, err
}
func uiaInspectDetailed(ctx context.Context, hwnd uintptr, pid, maxElements int) ([]UIElement, bool, []string, error) {
	res, err := uiaCall(ctx, "inspect", map[string]any{"hwnd": hwnd, "pid": pid, "max": maxElements})
	if err != nil {
		return nil, false, nil, err
	}
	raw, ok := res["elements"].([]any)
	if !ok {
		return nil, false, nil, nil
	}
	out := make([]UIElement, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, UIElement{
			Ref:        str(m["ref"]),
			ParentRef:  str(m["parentRef"]),
			Depth:      int(num(m["depth"])),
			Offscreen:  boolValue(m["offscreen"]),
			Patterns:   stringList(m["patterns"]),
			Mark:       int(num(m["mark"])),
			ID:         str(m["id"]),
			Name:       str(m["name"]),
			Type:       str(m["type"]),
			Value:      str(m["value"]),
			ValueKnown: m["valueKnown"] == true,
			ReadOnly:   m["readOnly"] == true,
			X:          int(num(m["x"])),
			Y:          int(num(m["y"])),
			Width:      int(num(m["width"])),
			Height:     int(num(m["height"])),
			Enabled:    boolValue(m["enabled"]),
			Handle:     uintptr(num(m["handle"])),
			Class:      str(m["class"]),
		})
	}
	return out, boolValue(res["truncated"]), stringList(res["warnings"]), nil
}

// uiaInvoke clicks/toggles/selects an element through its UIA pattern. The
// provider rejection is returned without replaying the action or guessing pixels.
func uiaInvoke(ctx context.Context, hwnd uintptr, pid int, elem UIElement) (map[string]any, error) {
	return uiaCall(ctx, "invoke", map[string]any{
		"hwnd": hwnd, "pid": pid, "ref": elem.Ref, "handle": elem.Handle, "elementId": elem.ID, "name": elem.Name, "role": elem.Type,
	})
}

// uiaSetValue sets an element's text through ValuePattern. It returns the
// element's HWND when the element has no ValuePattern, so the caller can fall
// back to WM_SETTEXT without a second tree walk.
func uiaSetValue(ctx context.Context, hwnd uintptr, pid int, elem UIElement, text string) (uintptr, error) {
	verificationTime := 1500 * time.Millisecond
	if deadline, ok := ctx.Deadline(); ok {
		verificationTime = min(verificationTime, max(0, time.Until(deadline)))
	}
	res, err := uiaCall(ctx, "setvalue", map[string]any{
		"hwnd": hwnd, "pid": pid, "ref": elem.Ref, "handle": elem.Handle, "elementId": elem.ID, "name": elem.Name, "role": elem.Type, "text": text, "timeoutMs": verificationTime.Milliseconds(),
	})
	if err != nil {
		return uintptr(num(res["handle"])), err
	}
	return 0, nil
}

// uiaFocus moves UIA focus to an element.
func uiaFocus(ctx context.Context, hwnd uintptr, elem UIElement) error {
	_, err := uiaCall(ctx, "focus", map[string]any{"hwnd": hwnd, "ref": elem.Ref, "handle": elem.Handle, "elementId": elem.ID, "name": elem.Name, "role": elem.Type})
	return err
}
