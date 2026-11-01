package apphost

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestActionRejectsOversizedBodyBeforeDispatch(t *testing.T) {
	m := NewManager()
	defer m.Close()
	env := m.Register("http-boundary", "HTTP boundary test")
	calls := 0
	m.OnChange = func(_, _ string) { calls++ }
	prefix := `{"action":"close","app":"missing"}`
	for _, suffix := range []string{" ", "invalid trailing JSON"} {
		body := prefix + strings.Repeat(" ", (1<<20)-len(prefix)) + suffix
		req := httptest.NewRequest(http.MethodPost, m.URL+"/action", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+env["FEATHER_APP_TOKEN"])
		reply := httptest.NewRecorder()
		m.serve(reply, req)
		if reply.Code != http.StatusRequestEntityTooLarge || calls != 0 {
			t.Fatalf("oversized request reached dispatch: status=%d calls=%d", reply.Code, calls)
		}
	}
}
