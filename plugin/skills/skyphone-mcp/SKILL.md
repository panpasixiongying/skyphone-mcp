---
name: skyphone-mcp
description: Control the local Windows desktop (windows, UI Automation tree, clicks, drags, scrolls, Unicode typing, hotkeys, clipboard, screenshots) and connected Android phones/emulators (adb + persistent scrcpy) via the skyphone_mcp MCP server. Use whenever the user asks to operate desktop apps, inspect the screen, automate GUI tasks, copy/paste between PC and phone, or control an Android device.
---

# skyphone-mcp (Desktop + Android)

Zero-subscription, Skydive-free local MCP plugin powered directly by the host agent.

## Recommended Workflow

1. **Discover targets first:** call `list_targets` to inspect monitors, foreground window, UI Automation availability, and any online `android:<serial>` devices.
2. **Prefer `ui_tree` + `click_element` before blind coordinate clicks:**
   - Desktop uses Windows UI Automation (`Invoke` / `Toggle` / `Select` / `ExpandCollapse` patterns first, mouse click fallback).
   - Android uses `uiautomator dump` with exact/prefix/substring ranking.
   - This is faster, more accurate across DPI scales, and uses far fewer tokens than repeated screenshots.
3. **Use `act_and_observe` for visual state changes:** executes one action (`click`, `click_element`, `drag`, `scroll`, `type_text`, `hotkey`, `nav`), waits for screen-diff settle, and returns the post-action JPEG screenshot (plus optional `include_ui: true`) in a single round-trip.
4. **Coordinate mapping:** when clicking a spot from `screenshot` or `act_and_observe`, convert image pixels `(ix, iy)` back to physical desktop coordinates with:
   `x = orig_bounds.left + ix * scale_x`, `y = orig_bounds.top + iy * scale_y`.
5. **Cross-device workflows:** pass `target: "desktop:local"` (default) or `target: "android:<serial>"`. Use `clipboard_get` / `clipboard_set` to transfer text between PC and phone.
6. **Chinese & Unicode text:** `type_text` handles full UTF-8 natively on Windows (`KEYEVENTF_UNICODE`, or `paste: true` for long/multiline text with automatic clipboard restore) and via warm `scrcpy` clipboard paste on Android.

## Android Notes

- Requires `adb` on `PATH` (or `SKYPHONE_ADB`; install on Windows via `winget install Google.PlatformTools`).
- For fast touch (~2 ms) and Chinese input on Android, run `skyphone-mcp.exe prefetch-scrcpy` once to cache SHA-256-verified `scrcpy-server-v5.1`.
- OEM security settings may be required if Android video works but taps do nothing (Xiaomi/Redmi: USB debugging Security settings; OPPO/OnePlus: Disable permission monitoring; vivo: USB simulated clicks).

## Safety Rules

- Do **not** type passwords, payment info, or sensitive credentials into banking/password apps (password managers are blocked by default via `SKYPHONE_DENY_APPS`).
- Confirm with the user before destructive actions (deleting files, sending messages/emails, making purchases, submitting forms).
- To lock the plugin into inspection-only mode, set `SKYPHONE_READ_ONLY=true`.
- If running remote HTTP mode (`--transport http`) for mobile clients like the Gemini app, bind loopback behind an HTTPS tunnel and always set a strong `--token` (`SKYPHONE_MCP_TOKEN`).
