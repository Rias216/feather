package browse

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBrokerRejectsUntrustedRequests(t *testing.T) {
	m := NewManager()
	defer m.Close()
	env := m.Register("owner", "agent")
	for _, tt := range []struct {
		name, token, origin, host, body string
		status                          int
	}{
		{"missing", "", "", "", `{"action":"inspect"}`, 401},
		{"wrong", "bad", "", "", `{"action":"inspect"}`, 401},
		{"origin", env["FEATHER_BROWSER_TOKEN"], "https://page.example", "", `{"action":"inspect"}`, 403},
		{"host", env["FEATHER_BROWSER_TOKEN"], "", "evil.example", `{"action":"inspect"}`, 403},
		{"owner", env["FEATHER_BROWSER_TOKEN"], "", "", `{"action":"inspect","owner":"other"}`, 400},
		{"target", env["FEATHER_BROWSER_TOKEN"], "", "", `{"action":"inspect","sessionId":"other"}`, 400},
		{"oversize", env["FEATHER_BROWSER_TOKEN"], "", "", `{"action":"eval","expression":"` + strings.Repeat("x", 1<<20) + `"}`, 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", m.URL+"/action", strings.NewReader(tt.body))
			r.Header.Set("Authorization", "Bearer "+tt.token)
			r.Header.Set("Origin", tt.origin)
			if tt.host != "" {
				r.Host = tt.host
			}
			w := httptest.NewRecorder()
			m.serve(w, r)
			if w.Code != tt.status {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	if strings.Contains(Guide, env["FEATHER_BROWSER_TOKEN"]) {
		t.Fatal("token in guide")
	}
}
func TestCancelledOwnerCannotStartBrowser(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("a", "one")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := m.Do(ctx, "a", Request{Action: "open", URL: "about:blank"}); e == nil {
		t.Fatal("cancelled request accepted")
	}
	if m.chrome != nil {
		t.Fatal("cancelled request started chrome")
	}
	m.Revoke("a")
	if _, e := m.Do(context.Background(), "a", Request{Action: "open"}); e == nil {
		t.Fatal("revoked owner accepted")
	}
}
func TestBrowserTimeoutCloseAndRetention(t *testing.T) {
	if _, e := findChrome(); e != nil {
		t.Skip(e)
	}
	m := NewManager()
	defer m.Close()
	m.Register("a", "one")
	ctx := context.Background()
	if _, e := m.Do(ctx, "a", Request{Action: "open", URL: "about:blank"}); e != nil {
		t.Fatal(e)
	}
	m.Do(ctx, "a", Request{Action: "eval", Expression: "window.retained=42"})
	v, e := m.Do(ctx, "a", Request{Action: "eval", Expression: "window.retained"})
	if e != nil || v != float64(42) {
		t.Fatal(v, e)
	}
	short, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if _, e = m.Do(short, "a", Request{Action: "eval", Expression: "new Promise(()=>{})"}); e == nil {
		t.Fatal("evaluation never timed out")
	}
	if _, e = m.Do(ctx, "a", Request{Action: "close"}); e != nil {
		t.Fatal(e)
	}
	if _, e = m.Do(ctx, "a", Request{Action: "frame"}); e != nil {
		t.Fatal("frame reopened closed tab")
	}
	if len(m.Tabs()) != 0 {
		t.Fatal("frame recreated closed tab")
	}
	if _, e = m.Do(ctx, "a", Request{Action: "open", URL: "about:blank"}); e != nil {
		t.Fatal(e)
	}
	if _, e = m.Do(ctx, "a", Request{Action: "open", URL: "file:///secret"}); e == nil {
		t.Fatal("privileged navigation")
	}
}
