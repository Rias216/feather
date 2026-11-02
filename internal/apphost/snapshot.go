package apphost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Keep the CLI and JSON API vocabulary identical.
func normalizeRequest(req Request) Request {
	req.Button = strings.ToLower(req.Button)
	switch req.Action {
	case "read":
		req.Action = "get"
	case "set", "fill":
		req.Action = "type"
	case "invoke":
		req.Action = "click"
	case "press":
		req.Action = "key"
	}
	switch req.Action {
	case "get", "type", "click", "focus", "key", "scroll", "expect", "wait":
		if req.Target != "" && !hasTarget(req) {
			parseTarget(&req, req.Target)
		}
	}
	return req
}

// Snapshot holds the target-window read lock in Do. Text and pixels describe
// the same root window, but the app may still change between observations.
func (m *Manager) doSnapshot(ctx context.Context, o *owner, req Request) (any, error) {
	inst, id := m.instanceFor(o, req.App)
	if inst == nil {
		return nil, fmt.Errorf("no active app instance; use feather app list or launch PATH")
	}
	req.App = id
	result := map[string]any{"app": id, "window": uintptr(inst.targetHWND)}
	if inst.Kind == "desktop" {
		result["windows"] = desktopWindowInventory(o, inst)
	}
	inspect := req
	inspect.Action = "inspect"
	value, inspectErr := m.doScoped(ctx, o, inspect)
	if inspectErr == nil {
		tree := value.(map[string]any)
		elements := tree["elements"].([]UIElement)
		filtered := filterSnapshot(elements, req)
		result["text"] = snapshotText(filtered)
		if req.Compact {
			result["text"] = compactSnapshotText(filtered, elements)
			if req.Geometry {
				lines := strings.Split(strings.TrimSuffix(result["text"].(string), "\n"), "\n")
				for i, e := range filtered {
					lines[i] += fmt.Sprintf(" bounds=%d,%d,%d,%d", e.X, e.Y, e.Width, e.Height)
				}
				result["text"] = strings.Join(lines, "\n") + "\n"
			}
		}
		result["matched"] = len(filtered)
		result["scanned"] = len(elements)
		// UIA refs/marks are discovery handles, not semantic UI changes. A
		// stable revision lets local observation wait through renderer updates.
		semantic := append([]UIElement(nil), filtered...)
		for i := range semantic {
			semantic[i].Ref, semantic[i].ParentRef = "", ""
			semantic[i].Mark, semantic[i].Handle = 0, 0
		}
		raw, _ := json.Marshal(semantic)
		sum := sha256.Sum256(raw)
		result["stateRevision"] = fmt.Sprint(result["window"]) + ":" + hex.EncodeToString(sum[:8])
		for _, key := range []string{"truncated", "incomplete", "warnings"} {
			result[key] = tree[key]
		}
	} else {
		result["inspectError"] = inspectErr.Error()
	}
	if req.Path != "" {
		capture := req
		capture.Action = "screenshot"
		frame, err := m.doFrame(o, capture)
		if err != nil {
			result["screenshotError"] = err.Error()
			if inspectErr != nil {
				return nil, fmt.Errorf("inspection: %v; screenshot: %w", inspectErr, err)
			}
		} else {
			result["screenshot"] = frame
		}
	} else if inspectErr != nil {
		return nil, inspectErr
	}
	return result, nil
}

// Observation for an unknown next state should not return the first transient
// renderer frame. Poll reads only, with a bounded quiet period. This is control
// stability, not proof that a background operation has completed.
func (m *Manager) observeSettled(ctx context.Context, o *owner, req Request) (any, error) {
	started, changed := time.Now(), time.Now()
	var previous string
	for {
		value, err := m.do(ctx, o, req)
		if err != nil {
			return nil, err
		}
		result := value.(map[string]any)
		revision, _ := result["stateRevision"].(string)
		if revision != previous {
			previous, changed = revision, time.Now()
		}
		stable := revision != "" && time.Since(changed) >= 300*time.Millisecond && time.Since(started) >= time.Second
		if stable || time.Since(started) >= 2*time.Second {
			result["settled"] = stable
			return result, nil
		}
		select {
		case <-ctx.Done():
			return value, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func filterSnapshot(elements []UIElement, req Request) []UIElement {
	filtered := make([]UIElement, 0, len(elements))
	query := strings.ToLower(req.Query)
	for _, e := range elements {
		if req.Overview {
			switch e.Type {
			case "Window", "MenuBar", "MenuItem", "Button", "Edit", "ComboBox", "TabItem", "CheckBox", "RadioButton", "Slider", "Spinner":
			case "Document":
				// Multiline native edits expose TextPattern as a Document, but
				// remain inputs that launch discovery must include.
				class := nativeControlClass(e.Class)
				if class != "edit" && !strings.HasPrefix(class, "richedit") {
					continue
				}
			default:
				continue
			}
		}
		if req.Interactive && (!e.Enabled || e.Offscreen || len(e.Patterns) == 0) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{e.Name, e.ID, e.Type, e.Value}, " ")), query) {
			continue
		}
		filtered = append(filtered, e)
	}
	return filtered
}

func snapshotText(elements []UIElement) string {
	var b strings.Builder
	for _, e := range elements {
		depth := min(max(e.Depth, 0), 20)
		fmt.Fprintf(&b, "%s[%d] %s %q", strings.Repeat("  ", depth), e.Mark, e.Type, e.Name)
		if e.Ref != "" {
			fmt.Fprintf(&b, " ref=%s", e.Ref)
		}
		if e.ID != "" {
			fmt.Fprintf(&b, " id=%q", e.ID)
		}
		if e.ValueKnown || e.Value != "" {
			fmt.Fprintf(&b, " value=%q", e.Value)
		}
		if e.ReadOnly {
			b.WriteString(" read-only")
		}
		if len(e.Patterns) > 0 {
			fmt.Fprintf(&b, " (%s)", strings.Join(e.Patterns, ","))
		}
		if !e.Enabled {
			b.WriteString(" disabled")
		}
		if e.Offscreen {
			b.WriteString(" offscreen")
		}
		fmt.Fprintf(&b, " bounds=%d,%d,%d,%d\n", e.X, e.Y, e.Width, e.Height)
	}
	return b.String()
}

func compactSnapshotText(elements, all []UIElement) string {
	ids, roles := map[string]int{}, map[string]int{}
	for _, e := range all {
		// Native selectors match IDs or names without case sensitivity. Count
		// each matching control once, including cross-field collisions.
		for alias := range map[string]bool{strings.ToLower(e.ID): true, strings.ToLower(e.Name): true} {
			if alias != "" {
				ids[alias]++
				roles[strings.ToLower(e.Type)+":"+alias]++
			}
		}
	}
	var text strings.Builder
	for _, e := range elements {
		target := e.Ref
		if e.ID != "" && ids[strings.ToLower(e.ID)] == 1 {
			target = "id:" + e.ID
		} else if e.Name != "" && roles[strings.ToLower(e.Type)+":"+strings.ToLower(e.Name)] == 1 {
			target = "role:" + e.Type + ":" + e.Name
		}
		if target == "" {
			target = fmt.Sprint(e.Mark)
		}
		fmt.Fprintf(&text, "%s %q target=%q", e.Type, e.Name, target)
		if e.ValueKnown || e.Value != "" {
			fmt.Fprintf(&text, " value=%q", e.Value)
		}
		if e.ReadOnly {
			text.WriteString(" read-only")
		}
		if !e.Enabled {
			text.WriteString(" disabled")
		}
		if e.Offscreen {
			text.WriteString(" offscreen")
		}
		if len(e.Patterns) > 0 {
			fmt.Fprintf(&text, " (%s)", strings.Join(e.Patterns, ","))
		}
		text.WriteByte('\n')
	}
	return text.String()
}
