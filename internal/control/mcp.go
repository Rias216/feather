package control

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
)

// MCP serves newline-delimited JSON-RPC on stdio. It forwards tools to the
// current window; it never starts another GUI or opens a global control port.
func MCP(input io.Reader, output io.Writer) error {
	var catalog Catalog
	if err := Request(context.Background(), "GET", "/tools", nil, &catalog); err != nil {
		return err
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), limit)
	encoder := json.NewEncoder(output)
	for scanner.Scan() {
		var request struct {
			Version string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Method  string          `json:"method"`
			Params  json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "invalid JSON"}}); err != nil {
				return err
			}
			continue
		}
		if len(request.ID) == 0 {
			continue
		} // Notifications do not receive replies.
		response := map[string]any{"jsonrpc": "2.0", "id": request.ID}
		var result any
		var rpcError error
		switch request.Method {
		case "initialize":
			var params struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(request.Params, &params)
			protocol := params.ProtocolVersion
			switch protocol {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				protocol = "2025-11-25"
			}
			result = map[string]any{"protocolVersion": protocol, "serverInfo": map[string]string{"name": "feather", "version": "1.0.0"}, "capabilities": map[string]any{"tools": map[string]any{}}, "instructions": catalog.Instructions}
		case "ping":
			result = map[string]any{}
		case "tools/list":
			result = map[string]any{"tools": catalog.Tools}
		case "tools/call":
			var call Call
			if err := json.Unmarshal(request.Params, &call); err != nil {
				rpcError = fmt.Errorf("invalid tool arguments")
				break
			}
			var value struct {
				Result json.RawMessage `json:"result"`
				Error  string          `json:"error"`
			}
			err := Request(context.Background(), "POST", "/call", call, &value)
			message := string(value.Result)
			if err != nil {
				value.Error = err.Error()
			}
			if value.Error != "" {
				message = value.Error
			}
			result = map[string]any{"content": []map[string]string{{"type": "text", "text": message}}, "isError": value.Error != ""}
		default:
			rpcError = fmt.Errorf("unknown method %q", request.Method)
		}
		if rpcError != nil {
			response["error"] = map[string]any{"code": -32601, "message": rpcError.Error()}
		} else {
			response["result"] = result
		}
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	return scanner.Err()
}
