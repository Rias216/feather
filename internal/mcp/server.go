// Package mcp implements the small MCP surface shared by Feather's local tools.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const MaxMessage = 16 << 20

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

type Content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type Result struct {
	Content           []Content      `json:"content"`
	StructuredContent map[string]any `json:"structuredContent,omitempty"`
	IsError           bool           `json:"isError,omitempty"`
}

func Text(text string) Result { return Result{Content: []Content{{Type: "text", Text: text}}} }

type Server struct {
	Name, Instructions string
	Tools              []Tool
	Call               func(context.Context, string, json.RawMessage) (Result, error)
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func failure(id json.RawMessage, code int, text string) map[string]any {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": text}}
}

// Handle returns nil for notifications. A tool failure stays a tool result, so
// clients retain partial evidence and can recover without replaying a write.
func (s Server) Handle(ctx context.Context, raw []byte) any {
	var request message
	if !json.Valid(raw) {
		return failure(nil, -32700, "invalid JSON")
	}
	if json.Unmarshal(raw, &request) != nil || request.JSONRPC != "2.0" || request.Method == "" || string(request.ID) == "null" {
		return failure(nil, -32600, "invalid JSON-RPC request")
	}
	if len(request.ID) == 0 {
		return nil
	}
	if request.ID[0] != '"' && (request.ID[0] < '0' || request.ID[0] > '9') && request.ID[0] != '-' {
		return failure(nil, -32600, "invalid request ID")
	}
	var result any
	switch request.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if json.Unmarshal(request.Params, &params) != nil || params.ProtocolVersion == "" {
			return failure(request.ID, -32602, "initialize requires protocolVersion")
		}
		version := params.ProtocolVersion
		switch version {
		case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			version = "2025-11-25"
		}
		result = map[string]any{"protocolVersion": version, "serverInfo": map[string]string{"name": s.Name, "version": "1.0.0"}, "capabilities": map[string]any{"tools": map[string]any{}}, "instructions": s.Instructions}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": s.Tools}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(request.Params, &params) != nil || params.Name == "" {
			return failure(request.ID, -32602, "tools/call requires name and object arguments")
		}
		if len(params.Arguments) == 0 {
			params.Arguments = json.RawMessage("{}")
		}
		if params.Arguments[0] != '{' {
			return failure(request.ID, -32602, "tool arguments must be an object")
		}
		known := false
		for _, tool := range s.Tools {
			known = known || tool.Name == params.Name
		}
		if !known {
			return failure(request.ID, -32602, "unknown tool: "+params.Name)
		}
		value, err := s.Call(ctx, params.Name, params.Arguments)
		if err != nil {
			value.IsError = true
			value.Content = append(value.Content, Content{Type: "text", Text: err.Error()})
		}
		if value.Content == nil {
			value.Content = []Content{}
		}
		result = value
	default:
		return failure(request.ID, -32601, "unknown method: "+request.Method)
	}
	return map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}
}

// ServeStdio accepts concurrent calls and cancellation without holding up other
// apps behind a slow provider. Only protocol messages are written to output.
func (s Server) ServeStdio(ctx context.Context, input io.Reader, output io.Writer) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), MaxMessage)
	encoder := json.NewEncoder(output)
	var mu, outputMu sync.Mutex
	var pending sync.WaitGroup
	calls := map[string]context.CancelFunc{}
	var writeErr error
	write := func(response any) {
		if response == nil {
			return
		}
		outputMu.Lock()
		defer outputMu.Unlock()
		if writeErr == nil {
			writeErr = encoder.Encode(response)
		}
	}
	for scanner.Scan() {
		raw := append([]byte(nil), scanner.Bytes()...)
		var request message
		_ = json.Unmarshal(raw, &request)
		if request.Method == "notifications/cancelled" && len(request.ID) == 0 {
			var params struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			if json.Unmarshal(request.Params, &params) == nil {
				mu.Lock()
				if cancel := calls[string(params.RequestID)]; cancel != nil {
					cancel()
				}
				mu.Unlock()
			}
			continue
		}
		if request.Method != "tools/call" || len(request.ID) == 0 {
			write(s.Handle(ctx, raw))
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
		key := string(request.ID)
		mu.Lock()
		if _, exists := calls[key]; exists {
			mu.Unlock()
			cancel()
			write(failure(request.ID, -32600, "request ID already in flight"))
			continue
		}
		calls[key] = cancel
		mu.Unlock()
		pending.Add(1)
		go func() {
			defer pending.Done()
			defer cancel()
			defer func() { mu.Lock(); delete(calls, key); mu.Unlock() }()
			write(s.Handle(callCtx, raw))
		}()
	}
	pending.Wait()
	if scanner.Err() != nil {
		return scanner.Err()
	}
	return writeErr
}

// ServeHTTP is stateless Streamable HTTP using JSON replies. Authentication,
// Host and Origin validation belong to the owner-scoped loopback host.
func (s Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "this MCP server uses POST with JSON responses", http.StatusMethodNotAllowed)
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxMessage))
	if err != nil {
		http.Error(w, "MCP message too large", http.StatusRequestEntityTooLarge)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	response := s.Handle(ctx, raw)
	if response == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		return
	}
}

func Object(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func Decode(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("invalid trailing tool arguments")
	}
	return nil
}
