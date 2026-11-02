package apphost

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type replacingReader struct {
	io.Reader
	once    sync.Once
	replace func()
}

func (r *replacingReader) Read(p []byte) (int, error) {
	r.once.Do(r.replace)
	return r.Reader.Read(p)
}

func TestAuthenticatedRequestCannotFollowReplacementOwner(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewManager()
	defer m.Close()
	env := m.Register("pane", "Original")
	body := &replacingReader{Reader: strings.NewReader(`{"action":"list"}`), replace: func() {
		m.Register("pane", "Replacement")
		o := m.owners["pane"]
		o.instances["new-app"] = &instanceInternal{Instance: Instance{ID: "new-app", Title: "Replacement private app"}}
		o.order = []string{"new-app"}
	}}
	r := httptest.NewRequest("POST", m.URL+"/action", body)
	r.Header.Set("Authorization", "Bearer "+env["FEATHER_APP_TOKEN"])
	w := httptest.NewRecorder()
	m.serve(w, r)
	if w.Code == 200 || strings.Contains(w.Body.String(), "Replacement private app") {
		t.Fatalf("old credential reached replacement owner: %d %s", w.Code, w.Body)
	}
}

func TestConcurrentOwnerRegistrationRevokesAllEarlierTokens(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewManager()
	defer m.Close()
	var group sync.WaitGroup
	for i := 0; i < 12; i++ {
		group.Go(func() { m.Register("pane", "Audit") })
	}
	group.Wait()
	if len(m.owners) != 1 || len(m.tokens) != 1 {
		t.Fatalf("registration retained %d owners and %d credentials", len(m.owners), len(m.tokens))
	}
}

func TestEmptyAppListIsAnArray(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := NewManager()
	defer m.Close()
	m.Register("pane", "Audit")
	apps, err := m.Do(context.Background(), "pane", Request{Action: "list"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(apps)
	if err != nil || string(raw) != "[]" {
		t.Fatalf("empty discovery result: %s %v", raw, err)
	}
	result, err := appToolResult("app_list", apps)
	if err != nil || result.StructuredContent["apps"] == nil {
		t.Fatalf("MCP list omitted apps: %+v %v", result, err)
	}
}
