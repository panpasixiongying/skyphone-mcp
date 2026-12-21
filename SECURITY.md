# Security Policy

## Reporting a Vulnerability

Please report security issues privately via **GitHub Security Advisories** instead of opening a public issue.

## Operational Security Model

- **No arbitrary shell tool:** The MCP server intentionally exposes no `exec` / PowerShell / shell execution tool.
- **Read-only mode:** Set `--read-only` or `SKYPHONE_READ_ONLY=true` to disable all mutating actions.
- **Sensitive app protection:** Text injection and paste operations are blocked by default against common password managers (configured via `SKYPHONE_DENY_APPS`, set to `none` to disable).
- **HTTP transport authentication:** Non-loopback `--transport http` binds require a Bearer token of at least 16 characters (`--token` or `SKYPHONE_MCP_TOKEN`), compared in constant time. `Origin` headers are checked to mitigate DNS rebinding on localhost.
- **Do not expose unauthenticated remote endpoints:** If tunneling `--transport http` for remote clients (such as the Gemini mobile app), always terminate TLS and enforce strong authentication.
- **Verified Android server binary:** `prefetch-scrcpy` downloads `scrcpy-server` v5.1 from the official Genymobile GitHub release and verifies its SHA-256 digest before caching.
