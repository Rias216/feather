//go:build windows

package apphost

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPrivateAndCompatibilityWindowHandoff(t *testing.T) {
	path := os.Getenv("FEATHER_LAB_FIXTURE")
	if path == "" {
		t.Skip("set FEATHER_LAB_FIXTURE")
	}
	for _, mode := range []string{"isolated", "compatibility"} {
		for _, arg := range []string{"--handoff", "--handoff-child"} {
			t.Run(mode+"/"+arg, func(t *testing.T) {
				m := NewManager()
				defer m.Close()
				m.Register("handoff", "tester")
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				res, err := m.Do(ctx, "handoff", Request{Action: "launch", Path: path, Args: []string{arg}, Mode: mode})
				if err != nil {
					t.Fatal(err)
				}
				first := res.(Instance)
				waited := make(chan error, 1)
				go func() {
					_, err := m.Do(ctx, "handoff", Request{Action: "wait", App: first.ID, ElementID: "Replacement ready", TimeoutMs: 8000})
					waited <- err
				}()
				var replacement Instance
				for ctx.Err() == nil {
					res, err = m.Do(ctx, "handoff", Request{Action: "list"})
					if err != nil {
						t.Fatal(err)
					}
					list := res.([]Instance)
					if len(list) != 1 {
						t.Fatal("handoff reaped the app", list)
					}
					if list[0].HWND != first.HWND {
						replacement = list[0]
						break
					}
					// Exercise the frame lane during the windowless gap too.
					_, _ = m.Do(ctx, "handoff", Request{Action: "frame", App: first.ID, MaxWidth: 160})
					time.Sleep(40 * time.Millisecond)
				}
				if replacement.ID != first.ID || replacement.Title != "App Lab replacement" {
					t.Fatal("replacement not followed", replacement)
				}
				select {
				case err := <-waited:
					if err != nil {
						t.Fatal("wait did not follow replacement", err)
					}
				case <-ctx.Done():
					t.Fatal("wait blocked window handoff")
				}
				if arg == "--handoff-child" && replacement.PID == first.PID {
					t.Fatal("child handoff retained the old PID")
				}
				if _, err := m.Do(ctx, "handoff", Request{Action: "click", App: first.ID, Window: first.HWND, Coordinates: true, X: 30, Y: 30}); err == nil {
					t.Fatal("queued input crossed the window handoff")
				}
				res, err = m.Do(ctx, "handoff", Request{Action: "inspect", App: first.ID})
				if err != nil {
					t.Fatal(err)
				}
				var edit UIElement
				for _, e := range res.(map[string]any)["elements"].([]UIElement) {
					if e.ID == "101" {
						edit = e
					}
				}
				if edit.Ref == "" {
					t.Fatal("replacement controls missing")
				}
				_, err = m.Do(ctx, "handoff", Request{Action: "type", App: first.ID, Ref: edit.Ref, Text: "after handoff"})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = m.Do(ctx, "handoff", Request{Action: "screenshot", App: first.ID}); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
