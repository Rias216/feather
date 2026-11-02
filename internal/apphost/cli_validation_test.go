package apphost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLIDoesNotSelectAnotherOwnersConnection(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("FEATHER_APP_URL", "")
	t.Setenv("FEATHER_APP_TOKEN", "")
	m := NewManager()
	defer m.Close()
	m.Register("other-owner", "Other")
	o := m.owners["other-owner"]
	o.instances["a1"] = &instanceInternal{Instance: Instance{ID: "a1"}}
	o.order = []string{"a1"}
	if err := CLI([]string{"select", "a1"}); err == nil || !strings.Contains(err.Error(), "explicitly select") {
		t.Fatalf("missing inherited connection was not rejected: %v", err)
	}
	if o.active != "" {
		t.Fatal("CLI mutated another owner's session")
	}
	if err := CLI([]string{"--connection", connectionFile(m.URL + "|other-owner"), "select", "a1"}); err != nil {
		t.Fatal("explicit connection failed:", err)
	}
}

func TestCLIRejectsMalformedClickBeforeSendingInput(t *testing.T) {
	for _, args := range [][]string{
		{"click", "id:apply", "--clicks", "oops"},
		{"click", "id:apply", "--clicks"},
		{"click", "id:apply", "--button"},
		{"click", "id:apply", "--typo"},
		{"click", "NaN", "20"},
		{"fill", "text without target"},
		{"type", "", "must not reach focus"},
		{"type", "id:", "must not reach focus"},
		{"key", "Ctrl+A", "hwnd:0"},
		{"scroll", "sideways"},
		{"scroll", "up", "0"},
		{"scroll", "up", "oops"},
		{"move", "1", "2", "3"},
		{"wait", "Apply", "--timeout", "oops"},
		{"wait", "Apply", "--timeout"},
		{"screenshot", "first.png", "second.png"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			if err := CLI(args); err == nil || strings.Contains(err.Error(), "connection") {
				t.Fatalf("input was not rejected before connection lookup: %v", err)
			}
		})
	}
}

func TestDirectFillRequiresTarget(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewManager()
	defer m.Close()
	m.Register("audit", "Audit")
	if _, err := m.Do(context.Background(), "audit", Request{Action: "fill", Text: "do not append"}); err == nil || !strings.Contains(err.Error(), "fill requires a target") {
		t.Fatal("direct fill changed into untargeted typing:", err)
	}
}

func TestCLIWaitPreservesSelectorAndTimeout(t *testing.T) {
	var got Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"found":true}`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test-token")
	if err := CLI([]string{"--app", "a1", "wait", "role:Button:Apply", "--timeout", "2000"}); err != nil {
		t.Fatal(err)
	}
	if got.Action != "wait" || got.App != "a1" || got.Role != "Button" || got.ElementID != "Apply" || got.TimeoutMs != 2000 {
		t.Fatalf("CLI changed wait arguments: %+v", got)
	}
}
