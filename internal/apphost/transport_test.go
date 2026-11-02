package apphost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppTransportRejectsUntrustedAndMalformedRequests(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewManager()
	defer m.Close()
	env := m.Register("audit", "Audit")
	for _, tc := range []struct {
		name, method, path, body, origin, host, auth string
		status                                       int
	}{
		{name: "valid empty list", method: "POST", path: "/action", body: `{"action":"list"}`, auth: "valid", status: 200},
		{name: "missing credential", method: "POST", path: "/action", body: `{}`, status: 401},
		{name: "wrong credential", method: "POST", path: "/action", auth: "invalid", status: 401},
		{name: "browser origin", method: "POST", path: "/action", auth: "valid", origin: "https://attacker.invalid", status: 403},
		{name: "rebound host", method: "POST", path: "/action", auth: "valid", host: "attacker.invalid", status: 403},
		{name: "wrong route", method: "POST", path: "/elsewhere", auth: "valid", status: 404},
		{name: "wrong method", method: "GET", path: "/action", auth: "valid", status: 405},
		{name: "empty", method: "POST", path: "/action", auth: "valid", status: 400},
		{name: "null", method: "POST", path: "/action", body: `null`, auth: "valid", status: 400},
		{name: "empty object", method: "POST", path: "/action", body: `{}`, auth: "valid", status: 400},
		{name: "array", method: "POST", path: "/action", body: `[]`, auth: "valid", status: 400},
		{name: "malformed", method: "POST", path: "/action", body: `{"action":`, auth: "valid", status: 400},
		{name: "wrong field type", method: "POST", path: "/action", body: `{"action":42}`, auth: "valid", status: 400},
		{name: "null text", method: "POST", path: "/action", body: `{"action":"fill","target":"id:editor","text":null}`, auth: "valid", status: 400},
		{name: "null coordinate", method: "POST", path: "/action", body: `{"action":"pointer","phase":"down","x":null,"y":10}`, auth: "valid", status: 400},
		{name: "null flow step input", method: "POST", path: "/action", body: `{"action":"flow","steps":[{"action":"type","text":"first"},{"action":"type","text":null}]}`, auth: "valid", status: 400},
		{name: "trailing object", method: "POST", path: "/action", body: `{"action":"list"}{}`, auth: "valid", status: 400},
		{name: "body limit", method: "POST", path: "/action", body: strings.Repeat(" ", (1<<20)+1), auth: "valid", status: 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, m.URL+tc.path, strings.NewReader(tc.body))
			if tc.auth == "valid" {
				r.Header.Set("Authorization", "Bearer "+env["FEATHER_APP_TOKEN"])
			} else if tc.auth != "" {
				r.Header.Set("Authorization", "Bearer "+tc.auth)
			}
			if tc.host != "" {
				r.Host = tc.host
			}
			r.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			m.serve(w, r)
			if w.Code != tc.status {
				t.Fatalf("HTTP %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
		})
	}
}

func TestLocalTransportNeverFollowsRedirectsOrReplaysRequests(t *testing.T) {
	called := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called++ }))
	defer target.Close()
	attempts := 0
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	if _, _, err := postActionContext(context.Background(), origin.URL, "test-credential", []byte(`{"action":"list"}`)); err == nil {
		t.Fatal("redirect treated as success")
	}
	if called != 0 || attempts != 1 {
		t.Fatalf("credential/request forwarded or replayed: target %d, origin %d", called, attempts)
	}
	for _, endpoint := range []string{"https://127.0.0.1:1234", "http://localhost:1234", "http://example.invalid:1234", "http://127.0.0.1"} {
		if _, _, err := postActionContext(context.Background(), endpoint, "test-credential", []byte(`{}`)); err == nil {
			t.Error("untrusted endpoint accepted:", endpoint)
		}
	}
}

func TestMCPInvalidArgumentsNeverReachAnApplication(t *testing.T) {
	calls := 0
	server := appMCP(func(context.Context, Request) (any, error) { calls++; return nil, nil })
	for _, raw := range []string{
		`null`, `[]`, `{}`, `{"action":null}`, `{"action":42}`, `{"action":"unknown"}`,
		`{"action":"fill","text":"no target"}`, `{"action":"fill","target":"id:editor","text":null}`,
		`{"action":"desktop","width":639}`, `{"action":"desktop","width":4097}`,
		`{"action":"flow","steps":[]}`, `{"action":"flow","steps":[null]}`,
		`{"action":"launch","path":"test.exe","unknown":true}`,
		`{"action":"pointer","phase":"invalid"}`, `{"action":"resize","width":1,"height":1}`,
	} {
		t.Run(raw, func(t *testing.T) {
			result, err := server.Call(context.Background(), "app", json.RawMessage(raw))
			if err == nil && !result.IsError {
				t.Fatal("invalid arguments accepted")
			}
		})
	}
	if calls != 0 {
		t.Fatalf("invalid MCP input reached the application %d times", calls)
	}
}
