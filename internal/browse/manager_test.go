package browse

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChromeIsolation(t *testing.T) {
	if _, e := findChrome(); e != nil {
		t.Skip(e)
	}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>Fixture</title><input id="name"><button id="go" onclick="document.querySelector('#result').textContent=document.querySelector('#name').value">Apply</button><p id="result">ready</p>`))
	}))
	defer fixture.Close()
	m := NewManager()
	defer m.Close()
	a := m.Register("1:1", "one")
	m.Register("2:1", "two")
	ctx := context.Background()
	do := func(id string, r Request) any {
		t.Helper()
		v, e := m.Do(ctx, id, r)
		if e != nil {
			t.Fatal(r.Action, e)
		}
		return v
	}
	for _, id := range []string{"1:1", "2:1"} {
		do(id, Request{Action: "open", URL: fixture.URL})
		for i := 0; i < 40; i++ {
			v, e := m.Do(ctx, id, Request{Action: "eval", Expression: `!!document.querySelector('#name')`})
			if e == nil && v == true {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	do("1:1", Request{Action: "type", Selector: "#name", Text: "hello"})
	do("1:1", Request{Action: "click", Selector: "#go"})
	if v := do("1:1", Request{Action: "eval", Expression: `document.querySelector('#result').textContent`}); v != "hello" {
		t.Fatal(v)
	}
	if v := do("2:1", Request{Action: "eval", Expression: `document.querySelector('#result').textContent`}); v != "ready" {
		t.Fatal("cross-owner mutation", v)
	}
	do("1:1", Request{Action: "eval", Expression: `localStorage.setItem('private','yes')`})
	if v := do("2:1", Request{Action: "eval", Expression: `localStorage.getItem('private')`}); v != nil {
		t.Fatal("shared storage", v)
	}
	do("1:1", Request{Action: "inspect"})
	v := do("1:1", Request{Action: "screenshot"})
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), "iVBOR") {
		t.Fatal("missing PNG")
	}
	for _, origin := range []string{"", "https://evil.example"} {
		r, _ := http.NewRequest("POST", m.URL+"/action", strings.NewReader(`{"action":"eval","expression":"1+2"}`))
		r.Header.Set("Authorization", "Bearer "+a["FEATHER_BROWSER_TOKEN"])
		r.Header.Set("Origin", origin)
		resp, e := http.DefaultClient.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		want := 200
		if origin != "" {
			want = 403
		}
		if resp.StatusCode != want {
			t.Fatal(resp.Status)
		}
	}
	m.Revoke("1:1")
	r, _ := http.NewRequest("POST", m.URL+"/action", strings.NewReader(`{"action":"inspect"}`))
	r.Header.Set("Authorization", "Bearer "+a["FEATHER_BROWSER_TOKEN"])
	resp, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal(resp.Status)
	}
}
