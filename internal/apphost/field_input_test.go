package apphost

import (
	"context"
	"encoding/json"
	"testing"
)

func TestFileBindingsAndCommitsRejectWholePacketBeforeWriting(t *testing.T) {
	calls := 0
	server := appMCP(func(context.Context, Request) (any, error) { calls++; return nil, nil })
	for _, bad := range []string{
		`{"action":"fill","target":"id:101","appFile":"../escape.txt"}`,
		`{"action":"fill","target":"id:101","appFile":"out.txt","text":"ambiguous"}`,
		`{"action":"press","target":"id:101","key":"Enter","commit":"Enter"}`,
		`{"action":"fill","target":"id:101","text":"hello","commit":"Ctrl+S"}`,
	} {
		_, err := server.Call(t.Context(), "app", json.RawMessage(`{"action":"flow","steps":[{"action":"fill","target":"id:101","text":"must not write"},`+bad+`]}`))
		if err == nil || calls != 0 {
			t.Fatal("invalid field packet reached app", bad, calls, err)
		}
	}
	req, err := appToolRequest("app_action", json.RawMessage(`{"action":"fill","target":"id:101","appFile":"output/file.png","commit":"Enter"}`))
	if err != nil || req.AppFile != "" || req.Commit != "" || len(req.Steps) != 1 || req.Steps[0].AppFile != "output/file.png" || req.Steps[0].Commit != "Enter" {
		t.Fatal(req, err)
	}
}
