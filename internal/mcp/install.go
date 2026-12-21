package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// InstallAgent identifies a target host agent configuration format.
type InstallAgent string

const (
	AgentClaude InstallAgent = "claude"
	AgentCursor InstallAgent = "cursor"
	AgentCodex  InstallAgent = "codex"
	AgentGemini InstallAgent = "gemini"
)

// InstallResult summarizes a config install operation.
type InstallResult struct {
	Agent  InstallAgent
	Target string
	Backup string
	Status string // installed | updated | skipped_exists
}

// InstallConfig registers binaryPath in the target agent's MCP config file idempotently with .bak backup.
func InstallConfig(agent InstallAgent, binaryPath string, customPath string, home string) (InstallResult, error) {
	if binaryPath == "" {
		return InstallResult{}, fmt.Errorf("binary path must not be empty")
	}
	target := resolveConfigPath(agent, customPath, home)
	existingBytes, err := os.ReadFile(target)
	if err != nil && !os.IsNotExist(err) {
		return InstallResult{}, err
	}
	hasExisting := err == nil && strings.TrimSpace(string(existingBytes)) != ""

	var updated string
	var status string
	switch agent {
	case AgentCodex:
		updated, status = mergeCodexTOML(string(existingBytes), binaryPath)
	case AgentClaude, AgentCursor, AgentGemini:
		updated, status, err = mergeMCPJSON(string(existingBytes), binaryPath)
		if err != nil {
			return InstallResult{}, err
		}
	default:
		return InstallResult{}, fmt.Errorf("unsupported agent %q (expected claude, cursor, codex, or gemini)", agent)
	}

	if status == "skipped_exists" {
		return InstallResult{Agent: agent, Target: target, Status: status}, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return InstallResult{}, err
	}
	var backup string
	if hasExisting {
		backup = target + ".bak"
		if err := os.WriteFile(backup, existingBytes, 0o600); err != nil {
			return InstallResult{}, err
		}
	}
	tmp := fmt.Sprintf("%s.tmp-%d", target, os.Getpid())
	if err := os.WriteFile(tmp, []byte(updated), 0o600); err != nil {
		return InstallResult{}, err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return InstallResult{}, err
	}
	return InstallResult{Agent: agent, Target: target, Backup: backup, Status: status}, nil
}

func resolveConfigPath(agent InstallAgent, customPath, home string) string {
	if customPath != "" {
		return customPath
	}
	switch agent {
	case AgentCodex:
		codexHome := os.Getenv("CODEX_HOME")
		if codexHome == "" {
			codexHome = filepath.Join(home, ".codex")
		}
		return filepath.Join(codexHome, "config.toml")
	case AgentGemini:
		return filepath.Join(home, ".gemini", "settings.json")
	case AgentClaude, AgentCursor:
		return filepath.Join(".", ".mcp.json")
	default:
		return filepath.Join(".", ".mcp.json")
	}
}

func mergeCodexTOML(existing, binaryPath string) (string, string) {
	trimmed := strings.TrimSpace(existing)
	if hasCodexTable(trimmed) {
		return existing, "skipped_exists"
	}
	var snippet string
	if !strings.Contains(binaryPath, "'") {
		snippet = fmt.Sprintf("[mcp_servers.skyphone_mcp]\ncommand = '%s'\nargs = [\"serve\"]\n", binaryPath)
	} else {
		snippet = fmt.Sprintf("[mcp_servers.skyphone_mcp]\ncommand = %q\nargs = [\"serve\"]\n", binaryPath)
	}
	if trimmed == "" {
		return snippet, "installed"
	}
	return trimmed + "\n\n" + snippet, "updated"
}

func hasCodexTable(tomlText string) bool {
	for _, raw := range strings.Split(tomlText, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") || strings.HasPrefix(line, "[[") {
			continue
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
		parts := strings.Split(inner, ".")
		if len(parts) == 2 {
			p0 := strings.Trim(strings.TrimSpace(parts[0]), `"'`)
			p1 := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			if p0 == "mcp_servers" && p1 == "skyphone_mcp" {
				return true
			}
		}
	}
	return false
}

func mergeMCPJSON(existing, binaryPath string) (string, string, error) {
	var root map[string]any
	status := "installed"
	if strings.TrimSpace(existing) == "" {
		root = map[string]any{}
	} else {
		if err := json.Unmarshal([]byte(existing), &root); err != nil {
			return "", "", fmt.Errorf("existing JSON config is invalid: %w", err)
		}
		if root == nil {
			return "", "", fmt.Errorf("existing JSON config must be an object")
		}
		status = "updated"
	}
	serversRaw, ok := root["mcpServers"]
	var servers map[string]any
	if !ok || serversRaw == nil {
		servers = map[string]any{}
		root["mcpServers"] = servers
	} else {
		s, ok := serversRaw.(map[string]any)
		if !ok {
			return "", "", fmt.Errorf("existing mcpServers field must be an object")
		}
		servers = s
	}
	if _, exists := servers["skyphone_mcp"]; exists {
		return existing, "skipped_exists", nil
	}
	servers["skyphone_mcp"] = map[string]any{
		"command": binaryPath,
		"args":    []string{"serve"},
	}
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", "", err
	}
	return string(out) + "\n", status, nil
}
