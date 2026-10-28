// Package control connects a controller to its Feather window over an ephemeral
// loopback API. The same API is available through the feather mcp stdio helper.
package control

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const limit = 1 << 20

type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

type Catalog struct {
	Tools        []Tool `json:"tools"`
	Instructions string `json:"instructions"`
}

type Call struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

type Handler func(context.Context, string, json.RawMessage) (any, error)

type Server struct {
	URL, Token string
	server     *http.Server
	once       sync.Once
}

func Start(ctx context.Context, catalog Catalog, call Handler) (*Server, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		listener.Close()
		return nil, err
	}
	s := &Server{URL: "http://" + listener.Addr().String(), Token: hex.EncodeToString(secret)}
	s.server = &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second}
	s.server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" || "http://"+r.Host != s.URL || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.Token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodGet && r.URL.Path == "/tools" {
			json.NewEncoder(w).Encode(catalog)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/call" {
			http.Error(w, "unknown endpoint", http.StatusNotFound)
			return
		}
		var request Call
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			http.Error(w, "invalid tool request", http.StatusBadRequest)
			return
		}
		if decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "trailing tool request", http.StatusBadRequest)
			return
		}
		known := false
		for _, tool := range catalog.Tools {
			known = known || tool.Name == request.Name
		}
		if !known {
			http.Error(w, "unknown tool", http.StatusBadRequest)
			return
		}
		callCtx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		value, err := call(callCtx, request.Name, request.Arguments)
		if err != nil {
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"result": value})
	})
	go s.server.Serve(listener)
	context.AfterFunc(ctx, s.Close)
	return s, nil
}

func (s *Server) Close() {
	s.once.Do(func() {
		s.server.Close()
	})
}

func (s *Server) Env() map[string]string {
	helper, _ := os.Executable()
	return map[string]string{"FEATHER_CONTROL_URL": s.URL, "FEATHER_CONTROL_TOKEN": s.Token, "FEATHER_CONTROL_HELPER": helper}
}

// Request only accepts a direct loopback connection, never a proxy or redirect.
func Request(ctx context.Context, method, path string, input, output any) error {
	endpoint, token := os.Getenv("FEATHER_CONTROL_URL"), os.Getenv("FEATHER_CONTROL_TOKEN")
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil || !net.ParseIP(parsed.Hostname()).IsLoopback() || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || token == "" {
		return fmt.Errorf("no active Feather controller connection")
	}
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 50 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Feather connection: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Feather connection returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
		return fmt.Errorf("Feather response exceeds 1 MiB")
	}
	if err := json.Unmarshal(data, output); err != nil {
		return fmt.Errorf("invalid Feather response: %w", err)
	}
	return nil
}

// CommandEnv replaces inherited connection values instead of duplicating them.
func CommandEnv(base []string, extra map[string]string) []string {
	result := make([]string, 0, len(base)+len(extra))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		replace := false
		for key := range extra {
			replace = replace || strings.EqualFold(name, key)
		}
		if !replace {
			result = append(result, entry)
		}
	}
	for key, value := range extra {
		result = append(result, key+"="+value)
	}
	return result
}
