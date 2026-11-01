package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProtocolNegotiationAndMalformedRequests(t *testing.T) {
	server := Server{Name: "test", Instructions: "Native tools", Tools: []Tool{{Name: "test"}}, Call: func(context.Context, string, json.RawMessage) (Result, error) { return Text("done"), nil }}
	for _, test := range []struct {
		raw  string
		code int
	}{
		{`{`, -32700}, {`[]`, -32600}, {`{"jsonrpc":"1.0","id":1,"method":"ping"}`, -32600},
		{`{"jsonrpc":"2.0","id":{},"method":"ping"}`, -32600},
		{`{"jsonrpc":"2.0","id":1,"method":"unknown"}`, -32601},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"other"}}`, -32602},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"test","arguments":[]}}`, -32602},
	} {
		reply := server.Handle(t.Context(), []byte(test.raw)).(map[string]any)
		if reply["error"].(map[string]any)["code"] != test.code {
			t.Fatalf("%s: %+v", test.raw, reply)
		}
	}
	for _, version := range []string{"2025-06-18", "future-version"} {
		raw := `{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"` + version + `"}}`
		reply := server.Handle(t.Context(), []byte(raw)).(map[string]any)["result"].(map[string]any)
		want := version
		if want == "future-version" {
			want = "2025-11-25"
		}
		if reply["protocolVersion"] != want || reply["instructions"] != "Native tools" {
			t.Fatal(reply)
		}
	}
}

func TestStdioCancellationDoesNotBlockOtherApps(t *testing.T) {
	input, writer := io.Pipe()
	output, reader := io.Pipe()
	defer input.Close()
	defer writer.Close()
	defer output.Close()
	defer reader.Close()
	entered := make(chan struct{})
	server := Server{Name: "test", Tools: []Tool{{Name: "slow"}, {Name: "fast"}}, Call: func(ctx context.Context, name string, _ json.RawMessage) (Result, error) {
		if name == "slow" {
			close(entered)
			<-ctx.Done()
			return Text("partial evidence"), ctx.Err()
		}
		return Text("other app remains responsive"), nil
	}}
	done := make(chan error, 1)
	go func() { done <- server.ServeStdio(t.Context(), input, reader) }()
	replies := make(chan map[string]any, 3)
	go func() {
		scan := bufio.NewScanner(output)
		for scan.Scan() {
			var reply map[string]any
			_ = json.Unmarshal(scan.Bytes(), &reply)
			replies <- reply
		}
	}()
	write := func(raw string) {
		t.Helper()
		if _, err := io.WriteString(writer, raw+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"slow"}}`)
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("slow call did not start")
	}
	write(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"fast"}}`)
	select {
	case reply := <-replies:
		if reply["id"] != float64(2) {
			t.Fatal(reply)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("slow app blocked other calls")
	}
	write(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	select {
	case reply := <-replies:
		result := reply["result"].(map[string]any)
		if reply["id"] != float64(1) || result["isError"] != true || len(result["content"].([]any)) != 2 {
			t.Fatal(reply)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled call did not finish")
	}
	writer.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stdio did not close")
	}
}

func TestStreamableHTTPNotificationsAndNoEventStream(t *testing.T) {
	server := Server{Name: "test"}
	for _, test := range []struct {
		method, body string
		status       int
	}{
		{"GET", "", http.StatusMethodNotAllowed},
		{"POST", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, http.StatusAccepted},
		{"POST", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, http.StatusOK},
	} {
		request := httptest.NewRequest(test.method, "/mcp", strings.NewReader(test.body))
		request.Header.Set("Content-Type", "application/json")
		reply := httptest.NewRecorder()
		server.ServeHTTP(reply, request)
		if reply.Code != test.status {
			t.Fatalf("%s: %d %s", test.method, reply.Code, reply.Body)
		}
		if reply.Code == http.StatusAccepted && reply.Body.Len() != 0 {
			t.Fatal("notification returned a body")
		}
	}
}
