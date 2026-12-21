package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"skyphone-mcp/internal/safety"
)

const (
	DefaultProtocolVersion = "2025-03-26"
	LegacyProtocolVersion  = "2024-11-05"
	ServerName             = "skyphone-mcp"
	ServerVersion          = "0.2.0"
)

// JSONRPCRequest represents a JSON-RPC 2.0 request or notification.
type JSONRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// JSONRPCResponse represents a JSON-RPC 2.0 response.
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

// JSONRPCError carries a standard JSON-RPC 2.0 error object.
type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ToolContent represents a single MCP content item (text or image).
type ToolContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

// ToolDefinition describes an MCP tool and its JSON Schema input.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Handler executes MCP tools against real adapters.
type Handler interface {
	Tools() []ToolDefinition
	CallTool(ctx context.Context, name string, args map[string]any) ([]ToolContent, error)
}

// Server dispatches JSON-RPC 2.0 MCP requests over stdio or Streamable HTTP.
type Server struct {
	Handler Handler
	Guard   *safety.Guard

	mu       sync.Mutex
	sessions map[string]struct{}
}

// NewServer constructs an MCP Server.
func NewServer(handler Handler, guard *safety.Guard) *Server {
	return &Server{
		Handler:  handler,
		Guard:    guard,
		sessions: make(map[string]struct{}),
	}
}

// Dispatch processes a single JSON-RPC request; returns nil for notifications.
func (s *Server) Dispatch(ctx context.Context, req JSONRPCRequest) *JSONRPCResponse {
	if len(bytes.TrimSpace(req.ID)) == 0 || bytes.Equal(bytes.TrimSpace(req.ID), []byte("null")) {
		return nil
	}
	var (
		res any
		err *JSONRPCError
	)
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		ver := negotiateProtocol(params.ProtocolVersion)
		res = map[string]any{
			"protocolVersion": ver,
			"capabilities": map[string]any{
				"tools": map[string]any{
					"listChanged": false,
				},
			},
			"serverInfo": map[string]any{
				"name":    ServerName,
				"version": ServerVersion,
			},
		}
	case "ping":
		res = map[string]any{}
	case "tools/list":
		res = map[string]any{"tools": s.Handler.Tools()}
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if uErr := json.Unmarshal(req.Params, &params); uErr != nil {
			err = &JSONRPCError{Code: -32602, Message: fmt.Sprintf("Invalid params: %v", uErr)}
			break
		}
		if params.Arguments == nil {
			params.Arguments = map[string]any{}
		}
		content, callErr := s.Handler.CallTool(ctx, params.Name, params.Arguments)
		if callErr != nil {
			res = map[string]any{
				"content": []ToolContent{{Type: "text", Text: callErr.Error()}},
				"isError": true,
			}
		} else {
			res = map[string]any{
				"content": content,
				"isError": false,
			}
		}
	default:
		err = &JSONRPCError{Code: -32601, Message: fmt.Sprintf("Method not found: %s", req.Method)}
	}

	return &JSONRPCResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result:  res,
		Error:   err,
	}
}

func negotiateProtocol(clientVer string) string {
	switch clientVer {
	case "2024-11-05", "2025-03-26", "2025-06-18":
		return clientVer
	default:
		return DefaultProtocolVersion
	}
}

// ServeStdio runs newline-delimited JSON-RPC 2.0 on in/out. Logs must only go to stderr.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var writeMu sync.Mutex
	writeResp := func(resp *JSONRPCResponse) error {
		b, err := json.Marshal(resp)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		writeMu.Lock()
		defer writeMu.Unlock()
		_, err = out.Write(b)
		return err
	}

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var req JSONRPCRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = writeResp(&JSONRPCResponse{
				JSONRPC: "2.0",
				Error:   &JSONRPCError{Code: -32700, Message: fmt.Sprintf("Parse error: %v", err)},
			})
			continue
		}
		if resp := s.Dispatch(ctx, req); resp != nil {
			if err := writeResp(resp); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

// HTTPHandler returns an http.Handler implementing MCP Streamable HTTP (2025-03-26) at /mcp and /healthz.
func (s *Server) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"server":"skyphone-mcp","version":"` + ServerVersion + `"}`))
	})
	mux.HandleFunc("/mcp", s.handleStreamableHTTP)
	return mux
}

func (s *Server) handleStreamableHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Mcp-Session-Id, MCP-Protocol-Version")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.Guard.AuthorizeHTTP(r); err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}

	switch r.Method {
	case http.MethodDelete:
		if sid := r.Header.Get("Mcp-Session-Id"); sid != "" {
			s.mu.Lock()
			delete(s.sessions, sid)
			s.mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		// Server-initiated SSE stream is not needed for request/response tool calls.
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	case http.MethodPost:
	default:
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 16*1024*1024))
	if err != nil {
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}
	var req JSONRPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, &JSONRPCResponse{
			JSONRPC: "2.0",
			Error:   &JSONRPCError{Code: -32700, Message: fmt.Sprintf("Parse error: %v", err)},
		})
		return
	}

	if req.Method == "initialize" {
		sid := newSessionID()
		s.mu.Lock()
		s.sessions[sid] = struct{}{}
		s.mu.Unlock()
		w.Header().Set("Mcp-Session-Id", sid)
	}

	resp := s.Dispatch(r.Context(), req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// ServeHTTP listens on addr using Streamable HTTP with safety validation.
func (s *Server) ServeHTTP(ctx context.Context, addr string) error {
	if err := s.Guard.ValidateHTTPBind(addr); err != nil {
		return err
	}
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           s.HTTPHandler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		err := httpSrv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		return err
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func newSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
