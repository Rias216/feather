package browse

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChromeIsolation(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live-Chrome isolation in -short mode")
	}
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

func TestInstancesAndNotes(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live-Chrome notes in -short mode")
	}
	if _, err := findChrome(); err != nil {
		t.Skip(err)
	}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<title>Notes fixture</title><input id="name"><button id="go" onclick="document.title=document.querySelector('#name').value"><span>Apply</span></button><div style="height:2000px">Page</div>`))
	}))
	defer fixture.Close()
	m := NewManager()
	defer m.Close()
	m.Register("a", "Agent")
	m.Register("b", "Other")
	do := func(owner string, r Request) any {
		t.Helper()
		v, err := m.Do(context.Background(), owner, r)
		if err != nil {
			t.Fatalf("%s: %v", r.Action, err)
		}
		return v
	}
	if v := do("a", Request{Action: "list"}).(map[string]any); v["count"] != 0 {
		t.Fatal("list created a page", v)
	}
	first := do("a", Request{Action: "new", URL: fixture.URL}).(map[string]any)["tab"].(string)
	wait := func(tab string) {
		t.Helper()
		for i := 0; i < 50; i++ {
			if do("a", Request{Action: "eval", Tab: tab, Expression: `!!document.querySelector('#name')`}) == true {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("fixture did not load")
	}
	wait(first)
	do("a", Request{Action: "eval", Expression: `localStorage.setItem('private','first')`})
	second := do("a", Request{Action: "new", URL: fixture.URL}).(map[string]any)["tab"].(string)
	wait(second)
	if second == first || do("a", Request{Action: "eval", Expression: `localStorage.getItem('private')`}) != nil {
		t.Fatal("instances share identity or storage")
	}
	if got := do("a", Request{Action: "eval", Tab: first, Expression: `localStorage.getItem('private')`}); got != "first" {
		t.Fatal("explicit targeting", got)
	}
	if _, err := m.Do(context.Background(), "b", Request{Action: "eval", Tab: first, Expression: `1`}); err == nil {
		t.Fatal("cross-owner target accepted")
	}
	do("a", Request{Action: "select", Tab: first})
	marks := do("a", Request{Action: "annotate"}).(map[string]any)
	if marks["count"].(float64) < 2 {
		t.Fatal("missing marks", marks)
	}
	do("a", Request{Action: "type", Mark: 1, Text: "Marked"})
	do("a", Request{Action: "click", Mark: 2})
	if got := do("a", Request{Action: "eval", Expression: `document.title`}); got != "Marked" {
		t.Fatal("marks did not control page", got)
	}
	do("a", Request{Action: "unannotate"})
	note := do("a", Request{Action: "note", X: 20, Y: 30, Text: "Fix spacing"}).(map[string]any)["note"].(Note)
	if note.ID != "n1" || note.URL != fixture.URL+"/" || note.X != 20 || note.Y != 30 {
		t.Fatal("note context", note)
	}
	snapshot := m.Tabs()
	do("a", Request{Action: "note-update", Note: note.ID, Text: "Fix padding"})
	if snapshot[0].Notes[0].Text != "Fix spacing" {
		t.Fatal("published notes mutated")
	}
	if got := do("a", Request{Action: "notes", Tab: second}).(map[string]any)["notes"].([]Note); len(got) != 0 {
		t.Fatal("notes crossed instances", got)
	}
	if _, err := m.Do(context.Background(), "a", Request{Action: "note-delete", Tab: second, Note: note.ID}); err == nil {
		t.Fatal("note deleted from another instance")
	}
	for _, request := range []Request{{Action: "note", X: math.NaN(), Text: "bad"}, {Action: "note", X: -1, Text: "bad"}, {Action: "note", Text: " "}, {Action: "note-update", Note: note.ID, Text: strings.Repeat("x", 4001)}, {Action: "note", Text: "stale", URL: "https://wrong.example"}} {
		if _, err := m.Do(context.Background(), "a", request); err == nil {
			t.Fatal("invalid note accepted", request.Action)
		}
	}
	inspected := do("a", Request{Action: "inspect"}).(map[string]any)
	if got := inspected["notes"].([]Note); len(got) != 1 || got[0].Text != "Fix padding" {
		t.Fatal("inspect omitted feedback", got)
	}
	point := do("a", Request{Action: "eval", Expression: `(()=>{const b=document.querySelector('#go span').getBoundingClientRect();return {x:b.x+b.width/2,y:b.y+b.height/2}})()`}).(map[string]any)
	pick := do("a", Request{Action: "pick", X: point["x"].(float64), Y: point["y"].(float64)}).(map[string]any)
	if pick["selector"] != "#go" || pick["tag"] != "button" || pick["elementText"] != "Apply" || pick["boxWidth"].(float64) < 10 {
		t.Fatal("element selection", pick)
	}
	if do("a", Request{Action: "eval", Expression: "document.title"}) != "Marked" {
		t.Fatal("selection clicked page")
	}
	element := do("a", Request{Action: "note", Kind: "element", Selector: "#go", Text: "Clarify this label"}).(map[string]any)["note"].(Note)
	if element.Kind != "element" || element.Tag != "button" || element.ElementText != "Apply" || element.BoxWidth <= 0 {
		t.Fatal("element context", element)
	}
	beforeMove := m.Tabs()[0].Notes
	do("a", Request{Action: "eval", Expression: `document.querySelector('#go').style.marginLeft='100px'`})
	moved := m.Tabs()[0].Notes[1]
	if moved.X < element.X+90 || beforeMove[1].X != element.X {
		t.Fatal("element anchor did not follow layout safely", moved)
	}
	do("a", Request{Action: "eval", Expression: `document.querySelector('#go').style.display='none'`})
	if !m.Tabs()[0].Notes[1].Missing {
		t.Fatal("hidden element retained outline")
	}
	do("a", Request{Action: "eval", Expression: `document.querySelector('#go').style.display=''`})
	if m.Tabs()[0].Notes[1].Missing {
		t.Fatal("restored element missing")
	}
	region := do("a", Request{Action: "note", Kind: "region", X: 30, Y: 50, BoxWidth: 140, BoxHeight: 70, Text: "Group these controls"}).(map[string]any)["note"].(Note)
	if region.Kind != "region" || region.BoxWidth != 140 || region.BoxHeight != 70 || region.Selector != "" {
		t.Fatal("rectangle context", region)
	}
	for _, request := range []Request{
		{Action: "pick", X: math.Inf(1)},
		{Action: "note", Kind: "region", Text: "bad", BoxWidth: -5, BoxHeight: 20},
		{Action: "note", Kind: "region", Text: "bad", BoxWidth: 20000, BoxHeight: 20},
		{Action: "note", Kind: "region", Text: "bad", BoxWidth: math.NaN(), BoxHeight: 20},
		{Action: "note", Kind: "element", Text: "missing", Selector: "#missing"},
		{Action: "note", Kind: "invalid", Text: "bad"},
	} {
		if _, err := m.Do(context.Background(), "a", request); err == nil {
			t.Fatal("invalid annotation accepted", request.Kind)
		}
	}
	if got := do("a", Request{Action: "inspect"}).(map[string]any)["notes"].([]Note); len(got) != 3 || got[1].Selector != "#go" || got[2].BoxWidth != 140 {
		t.Fatal("agent annotation context", got)
	}
	do("a", Request{Action: "resize", Width: 800, Height: 600})
	resized := m.Tabs()[0].Notes
	if resized[1].Width != 800 || resized[2].Width != region.Width {
		t.Fatal("annotation resize anchors", resized)
	}
	late := do("a", Request{Action: "note", Kind: "element", Selector: "#go", Text: "Survives resize", URL: fixture.URL + "/", Width: 1, Height: 1, ScrollY: 200}).(map[string]any)["note"].(Note)
	if late.Width != 800 {
		t.Fatal("element save did not resolve current viewport", late)
	}
	do("a", Request{Action: "note-delete", Note: late.ID})
	do("a", Request{Action: "note-delete", Note: element.ID})
	do("a", Request{Action: "note-delete", Note: region.ID})
	do("a", Request{Action: "open", URL: fixture.URL + "/other"})
	if got := do("a", Request{Action: "notes"}).(map[string]any)["notes"].([]Note); got[0].URL != note.URL {
		t.Fatal("navigation moved note anchor", got)
	}
	do("a", Request{Action: "note-delete", Note: note.ID})
	if got := do("a", Request{Action: "notes"}).(map[string]any)["notes"].([]Note); len(got) != 0 {
		t.Fatal("note not deleted", got)
	}
	do("a", Request{Action: "close", Tab: first})
	if got := do("a", Request{Action: "list"}).(map[string]any); got["count"] != 1 || got["active"] != second {
		t.Fatal("close lost remaining instance", got)
	}
	for i := 1; i < maxInstances; i++ {
		do("a", Request{Action: "new"})
	}
	if _, err := m.Do(context.Background(), "a", Request{Action: "new"}); err == nil {
		t.Fatal("instance cap exceeded")
	}
	for _, tab := range m.Tabs() {
		do("a", Request{Action: "close", Tab: tab.ID})
	}
	if len(m.Tabs()) != 0 {
		t.Fatal("closed instances still published")
	}
}
