package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testServer(t *testing.T, handler Handler) *Server {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server, err := Start(ctx, Catalog{Tools: []Tool{{Name: "test", Description: "test tool", InputSchema: map[string]any{"type": "object"}}}, Instructions: "Use the current Feather window."}, handler)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	for key, value := range server.Env() {
		t.Setenv(key, value)
	}
	return server
}

func TestControlRequiresWindowTokenAndRejectsBrowserOrigins(t *testing.T) {
	var calls atomic.Int32
	server := testServer(t, func(context.Context, string, json.RawMessage) (any, error) { calls.Add(1); return "ok", nil })
	for _, tt := range []struct {
		token, origin, host, body string
		want                      int
	}{
		{"", "", "", `{"name":"test","arguments":{}}`, 401},
		{"wrong", "", "", `{"name":"test","arguments":{}}`, 401},
		{server.Token, "https://example.com", "", `{"name":"test","arguments":{}}`, 401},
		{server.Token, "", "evil.example", `{"name":"test","arguments":{}}`, 401},
		{server.Token, "", "", `{"name":"unknown","arguments":{}}`, 400},
		{server.Token, "", "", `{"name":"test","arguments":{}} {}`, 400},
		{server.Token, "", "", `{"name":"test","arguments":{}}`, 200},
	} {
		request, _ := http.NewRequest("POST", server.URL+"/call", strings.NewReader(tt.body))
		request.Header.Set("Authorization", "Bearer "+tt.token)
		request.Header.Set("Origin", tt.origin)
		if tt.host != "" {
			request.Host = tt.host
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tt.want {
			t.Fatalf("HTTP %d, want %d", response.StatusCode, tt.want)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("unauthorized call reached Feather: %d", calls.Load())
	}
}

func TestMCPHandshakeToolsAndErrors(t *testing.T) {
	testServer(t, func(_ context.Context, _ string, args json.RawMessage) (any, error) {
		if bytes.Contains(args, []byte("fail")) {
			return nil, errors.New("target changed")
		}
		return map[string]any{"focused": 42}, nil
	})
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}` + "\n" +
		`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
		`{"jsonrpc":"2.0","id":"list","method":"tools/list"}` + "\n" +
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"test","arguments":{}}}` + "\n" +
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"test","arguments":{"fail":true}}}` + "\n")
	var output bytes.Buffer
	if err := MCP(input, &output); err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&output)
	var replies []map[string]any
	for {
		var reply map[string]any
		err := decoder.Decode(&reply)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		replies = append(replies, reply)
	}
	if len(replies) != 4 {
		t.Fatalf("MCP response count %d", len(replies))
	}
	if replies[0]["result"].(map[string]any)["protocolVersion"] != "2025-06-18" || replies[1]["id"] != "list" {
		t.Fatal("handshake or request IDs lost")
	}
	for i, want := range []bool{false, true} {
		if replies[i+2]["result"].(map[string]any)["isError"] != want {
			t.Fatalf("tool response %+v", replies[i+2])
		}
	}
}

func TestControlCancelsInFlightAndClosesConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	server, err := Start(ctx, Catalog{Tools: []Tool{{Name: "test"}}}, func(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	for key, value := range server.Env() {
		t.Setenv(key, value)
	}
	done := make(chan error, 1)
	go func() {
		var reply any
		done <- Request(context.Background(), "POST", "/call", Call{Name: "test", Arguments: json.RawMessage(`{}`)}, &reply)
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("tool never started")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled tool did not stop")
	}
	server.Close()
	var catalog Catalog
	if err := Request(context.Background(), "GET", "/tools", nil, &catalog); err == nil {
		t.Fatal("closed voice connection remained accessible")
	}
}

func TestControlClientRejectsNonLoopbackAndReplacesInheritedCredentials(t *testing.T) {
	for _, endpoint := range []string{"http://example.com", "https://127.0.0.1", "http://127.0.0.1/path", "http://user@127.0.0.1", "http://127.0.0.1?token=x"} {
		t.Setenv("FEATHER_CONTROL_URL", endpoint)
		t.Setenv("FEATHER_CONTROL_TOKEN", "test")
		if err := Request(context.Background(), "GET", "/tools", nil, new(any)); err == nil {
			t.Fatalf("accepted %s", endpoint)
		}
	}
	got := CommandEnv([]string{"PATH=keep", "feather_control_token=old", "FEATHER_CONTROL_TOKEN=older"}, map[string]string{"FEATHER_CONTROL_TOKEN": "new"})
	if fmt.Sprint(got) != "[PATH=keep FEATHER_CONTROL_TOKEN=new]" {
		t.Fatalf("inherited credentials duplicated: %v", got)
	}
}
