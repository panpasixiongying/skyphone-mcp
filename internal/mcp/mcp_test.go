package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skyphone-mcp/internal/safety"
)

func TestServerStdioAndStreamableHTTP(t *testing.T) {
	guard := &safety.Guard{ReadOnly: true, Token: "token-0123456789abcdef"}
	ctrl := NewController(guard)
	defer ctrl.Close()
	srv := NewServer(ctrl, guard)

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"click","arguments":{"x":10,"y":10}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_windows","arguments":{}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio error: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 responses (notification skipped), got %d: %s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"2025-03-26"`) {
		t.Fatalf("unexpected initialize response: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"act_and_observe"`) || !strings.Contains(lines[1], `"ui_tree"`) {
		t.Fatalf("missing expected tools: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"isError":true`) || !strings.Contains(lines[2], "read-only") {
		t.Fatalf("expected read-only rejection on click: %s", lines[2])
	}

	// Verify Streamable HTTP auth + MCP call.
	ts := httptest.NewServer(srv.HTTPHandler())
	defer ts.Close()

	req, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":9,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	req2, _ := http.NewRequest("POST", ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":9,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`))
	req2.Header.Set("Authorization", "Bearer token-0123456789abcdef")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || resp2.Header.Get("Mcp-Session-Id") == "" {
		t.Fatalf("expected 200 with Mcp-Session-Id, got %d sid=%q", resp2.StatusCode, resp2.Header.Get("Mcp-Session-Id"))
	}
}

func TestInstallConfigIdempotency(t *testing.T) {
	dir := t.TempDir()
	bin := `C:\tools\skyphone-mcp.exe`

	// JSON merge (Gemini CLI / Claude / Cursor).
	jsonPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(jsonPath, []byte(`{"theme":"dark","mcpServers":{"other":{"command":"x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r1, err := InstallConfig(AgentGemini, bin, jsonPath, dir)
	if err != nil || r1.Status != "updated" || r1.Backup == "" {
		t.Fatalf("unexpected r1: %+v err=%v", r1, err)
	}
	r2, err := InstallConfig(AgentGemini, bin, jsonPath, dir)
	if err != nil || r2.Status != "skipped_exists" {
		t.Fatalf("expected skipped_exists, got %+v err=%v", r2, err)
	}
	raw, _ := os.ReadFile(jsonPath)
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	servers := parsed["mcpServers"].(map[string]any)
	if servers["other"] == nil || servers["skyphone_mcp"] == nil {
		t.Fatalf("lost server entry: %+v", servers)
	}

	// TOML merge (Codex) keeps Windows backslashes uncorrupted.
	tomlPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(tomlPath, []byte("model = \"gpt-5\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tr1, err := InstallConfig(AgentCodex, bin, tomlPath, dir)
	if err != nil || tr1.Status != "updated" {
		t.Fatalf("unexpected codex r1: %+v err=%v", tr1, err)
	}
	tomlBody, _ := os.ReadFile(tomlPath)
	if !strings.Contains(string(tomlBody), `command = 'C:\tools\skyphone-mcp.exe'`) {
		t.Fatalf("unexpected TOML command escaping:\n%s", string(tomlBody))
	}
	tr2, err := InstallConfig(AgentCodex, bin, tomlPath, dir)
	if err != nil || tr2.Status != "skipped_exists" {
		t.Fatalf("expected codex skipped_exists, got %+v err=%v", tr2, err)
	}
}
