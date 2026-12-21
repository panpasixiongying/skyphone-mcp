<div align="center">

[简体中文](../README.md) · **English**

<img src="../plugin/assets/logo.svg" alt="skyphone-mcp logo" width="84" />

# skyphone-mcp

**Zero-subscription, single-binary MCP plugin for controlling your Windows desktop and Android phone directly from any AI Agent.**

Pure Go standard library (`CGO_ENABLED=0`) · Win32 + Windows UI Automation · `adb` + persistent `scrcpy` v5.1 · `stdio` + Streamable HTTP (`2025-03-26`)

</div>

---

## Why skyphone-mcp?

Inspired by [qybaihe/skyphone](https://github.com/qybaihe/skyphone), `skyphone-mcp` drops the ChatGPT Skydive protocol and OAuth requirements completely and lets **your own AI Agent** (Antigravity, Claude Code, Codex, Cursor, Gemini CLI — or remote HTTPS clients like the Gemini mobile app) act as the brain over standard MCP.

| Feature | Benefit |
| :--- | :--- |
| **Desktop + Android unified** | One plugin controls Windows desktop apps (`desktop:local`) and connected Android devices (`android:<serial>`), including shared PC clipboard bridging. |
| **Zero external Go dependencies** | Single ~8 MB static binary (`skyphone-mcp.exe`) + 14 KB warm `.NET 4.x` UI Automation worker (`skyphone-uia.exe`). |
| **Measured low latency** | `clipboard_get` **0.1 ms** · `list_windows` **3.3 ms** · warm `ui_tree` **6.4 ms** · window screenshot **23 ms** · full 1080p JPEG **57 ms** (tested on Windows 10). |
| **Background window capture** | `screenshot` supports `PrintWindow(PW_RENDERFULLCONTENT)` via zero-copy `CreateDIBSection` + `GdiFlush`, even for occluded windows and remote-desktop drivers. |
| **Fewer LLM round-trips** | `ui_tree` + `click_element` (UIA `Invoke`/`Toggle`/`Select` first) and `act_and_observe` (action + `128×72` diff-gated settle wait + screenshot in one call). |
| **Chinese & Unicode friendly** | Auto-selects clipboard paste with automatic clipboard restore for non-ASCII / multiline text so active IMEs don't swallow keystrokes. |
| **Persistent `scrcpy` pool** | Reuses SHA-256-verified `scrcpy-server-v5.1` TCP control sockets with 5-minute idle TTL cleanup (falls back cleanly to `adb shell input`). |
| **Dual transport + guardrails** | `stdio` by default; optional Streamable HTTP (`--transport http`) with mandatory Bearer token on non-loopback binds, `--read-only`, and `SKYPHONE_DENY_APPS` password-manager blocking. |

---

## Quick Install

### From Release Zip (Windows x64)

Download `skyphone-mcp-windows-x64-v0.2.0.zip` from Releases, extract it, and run:

```powershell
# Install into Antigravity + Claude Code + Cursor + Codex + Gemini CLI
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent all

# Or target a single agent
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent antigravity
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent codex
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent gemini
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent claude
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent cursor
```

### Build from Source (Windows 10/11)

Requires **Go 1.27+** (no C/C++ toolchain needed) and built-in Windows **.NET Framework 4.x `csc.exe`**:

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1 -Install -Package
```

This builds `dist\skyphone-mcp.exe` and `dist\skyphone-uia.exe`, runs `go test -v ./...`, installs into `%USERPROFILE%\.gemini\config\plugins\skyphone-mcp`, and outputs `dist\skyphone-mcp-windows-x64-v0.2.0.zip` + `.sha256`.

---

## Android Setup (Optional)

1. Install `adb` (`winget install Google.PlatformTools`) or set `SKYPHONE_ADB`.
2. Download and SHA-256-verify `scrcpy-server` v5.1 for low-latency control & Chinese input:

```powershell
skyphone-mcp.exe prefetch-scrcpy
```

3. Verify your environment:

```powershell
skyphone-mcp.exe doctor
```

---

## Streamable HTTP Mode (Remote Clients / Gemini App)

The consumer Gemini mobile app only connects to **remote HTTPS MCP** servers (Streamable HTTP, not local `stdio`). Run `skyphone-mcp` on loopback with a strong token behind your own HTTPS tunnel (e.g. Cloudflare Tunnel or Tailscale Funnel):

```powershell
skyphone-mcp.exe serve --transport http --bind 127.0.0.1:8788 --token "<16+ char random token>"
```

Non-loopback binds refuse to start without `--token` (`SKYPHONE_MCP_TOKEN`). Pass `--read-only` (`SKYPHONE_READ_ONLY=true`) when you only want inspection tools enabled.

---

## Included MCP Tools (16)

| Category | Tools |
| :--- | :--- |
| **Discovery & Windows** | `list_targets`, `list_windows`, `window_action` (`focus`, `minimize`, `maximize`, `restore`, `close`, `move_resize`) |
| **Observation** | `screenshot` (full screen, monitor, or background window + scale metadata), `ui_tree` (Windows UIA / Android UIAutomator) |
| **Action** | `click`, `click_element`, `drag`, `scroll`, `type_text`, `hotkey`, `nav`, `launch_app` |
| **Cross-Device & Loop** | `clipboard_get`, `clipboard_set`, `act_and_observe` |

---

## Environment Variables

| Variable | Purpose |
| :--- | :--- |
| `SKYPHONE_ADB` | Custom path to `adb` executable |
| `SKYPHONE_SCRCPY_SERVER` | Custom path to `scrcpy-server-v5.1` |
| `SKYPHONE_UIA_HELPER` | Custom path to `skyphone-uia.exe` |
| `SKYPHONE_READ_ONLY` | Set `true` / `1` to block all mutating actions |
| `SKYPHONE_DENY_APPS` | Comma-separated process/window substrings blocked from text input (`none` to disable) |
| `SKYPHONE_MCP_TOKEN` | Bearer token for `--transport http` |

---

## Credits & License

- Protocol constants, SHA-256-verified `scrcpy-server` v5.1 flow, Android app alias mappings, and UIAutomator ranking inspired by [qybaihe/skyphone](https://github.com/qybaihe/skyphone) (`MIT OR Apache-2.0`).
- Licensed under the [MIT License](../LICENSE).
