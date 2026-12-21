# skyphone-mcp Plugin

Lightweight, zero-subscription local MCP plugin giving AI agents direct control over:

- **Windows Desktop (`desktop:local`)**: DPI-aware screenshots (full screen, monitor, or window), window enumeration & management, warm Windows UI Automation (`ui_tree`, `click_element`), `SendInput` mouse/drag/scroll/Unicode typing/hotkeys, clipboard get/set, safe app launch, and screen-diff `act_and_observe`.
- **Android (`android:<serial>`)**: `adb` discovery, screenshots, `uiautomator` element grounding, app aliases, `nav`, and a persistent SHA-256-verified `scrcpy-server-v5.1` control pool with idle TTL cleanup.

## Transports

- **Stdio (default)** — ready for Antigravity, Claude Code, Codex, Cursor, and Gemini CLI.
- **Streamable HTTP (`--transport http`)** — ready for remote HTTPS-tunneled clients (e.g., Gemini mobile app Connected Apps). Non-loopback binds require a strong `--token` (`SKYPHONE_MCP_TOKEN`).

## Quick Commands

```powershell
# Health check
.\bin\skyphone-mcp.exe doctor

# Download & SHA-256-verify scrcpy-server v5.1 for fast Android control & Chinese input
.\bin\skyphone-mcp.exe prefetch-scrcpy

# Register in other agents
.\bin\skyphone-mcp.exe install --agent claude
.\bin\skyphone-mcp.exe install --agent codex
.\bin\skyphone-mcp.exe install --agent cursor
.\bin\skyphone-mcp.exe install --agent gemini

# Optional Streamable HTTP mode (loopback)
.\bin\skyphone-mcp.exe serve --transport http --bind 127.0.0.1:8788 --token "<strong-random-token>"
```
