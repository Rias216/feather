package apphost

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRequestRejectsNullValuesBeforeInput(t *testing.T) {
	for _, raw := range []string{
		`null`,
		`{"action":"fill","target":"id:editor","text":null}`,
		`{"action":"pointer","phase":"down","x":null,"y":10}`,
		`{"action":"key","key":"Enter","window":null}`,
		`{"action":"launch","path":"app.exe","args":[null]}`,
		`{"action":"stroke","points":[[0,null],[10,10]]}`,
		`{"action":"flow","steps":[{"action":"fill","target":"id:editor","text":"first"},{"action":"type","text":null}]}`,
	} {
		var req Request
		if err := json.Unmarshal([]byte(raw), &req); err == nil {
			t.Errorf("null input accepted: %s", raw)
		}
	}
}

func TestRequestPreservesExplicitEmptyValues(t *testing.T) {
	for _, raw := range []string{
		`{"action":"fill","target":"id:editor","text":""}`,
		`{"action":"pointer","phase":"down","x":0,"y":0}`,
		`{"action":"launch","path":"app.exe","args":null}`,
		`{"action":"launch","path":"app.exe","args":[""]}`,
		`{"action":"flow","steps":null}`,
		`{"action":"list","docked":null}`,
	} {
		var req Request
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			t.Errorf("explicit empty/omitted input rejected: %s: %v", raw, err)
		}
	}
}

func TestRequestDecodingPreservesSelectedAppAndRejectsNestedFlows(t *testing.T) {
	req := Request{App: "selected-app"}
	if err := json.Unmarshal([]byte(`{"action":"fill","target":"id:editor","text":""}`), &req); err != nil || req.App != "selected-app" || req.Text != "" {
		t.Fatalf("decoding lost CLI defaults or an intentional clear: %+v %v", req, err)
	}
	raw := strings.Repeat(`{"action":"flow","steps":[`, 250) + `{"action":"type","text":"do not deliver"}` + strings.Repeat(`]}`, 250)
	if err := json.Unmarshal([]byte(raw), &req); err == nil {
		t.Fatal("deeply nested flows were accepted")
	}
	raw = `{"action":"stroke","points":` + strings.Repeat("[", 250) + "null" + strings.Repeat("]", 250) + "}"
	if err := json.Unmarshal([]byte(raw), &req); err == nil {
		t.Fatal("deeply nested null coordinates were accepted")
	}
}

func TestJSONEmptyTargetCannotFallBackToFocusedInput(t *testing.T) {
	for _, raw := range []string{
		`{"action":"type","target":"","text":"must not type"}`,
		`{"action":"key","target":"","key":"Ctrl+A"}`,
		`{"action":"flow","steps":[{"action":"type","target":"","text":"must not type"}]}`,
	} {
		var req Request
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			t.Fatal(err)
		}
		req = normalizeRequest(req)
		err := validateInput(req)
		if req.Action == "flow" {
			err = validateFlow(req)
		}
		if err == nil {
			t.Errorf("explicit empty target was accepted: %s", raw)
		}
	}
}

func FuzzRequestJSON(f *testing.F) {
	for _, input := range []string{`null`, `{}`, `{"action":"list"}`, `{"action":"type","text":null}`, `{"action":"type","target":"","text":"must not type"}`, `{"action":"flow","steps":[null]}`, `{"action":"stroke","points":[[0,0],[1,1]]}`} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		var req Request
		if json.Unmarshal([]byte(input), &req) == nil {
			req = normalizeRequest(req)
			_ = validateInput(req)
			if req.Action == "flow" {
				_ = validateFlow(req)
			}
		}
	})
}
