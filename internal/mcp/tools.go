package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"strings"
	"time"

	"skyphone-mcp/internal/android"
	"skyphone-mcp/internal/desktop"
	"skyphone-mcp/internal/safety"
)

const DefaultTarget = "desktop:local"

// Controller implements Handler over both Windows desktop and Android (adb + persistent scrcpy).
type Controller struct {
	Guard  *safety.Guard
	UIA    *desktop.UIAClient
	Adb    *android.Adb
	Scrcpy *android.ScrcpyPool
}

// NewController constructs a unified Desktop + Android MCP tool handler.
func NewController(guard *safety.Guard) *Controller {
	adb := android.DiscoverAdb()
	return &Controller{
		Guard:  guard,
		UIA:    desktop.NewUIAClient(),
		Adb:    adb,
		Scrcpy: android.NewScrcpyPool(adb, 5*time.Minute),
	}
}

// Close releases persistent workers (UIA helper + warm scrcpy sockets).
func (c *Controller) Close() {
	if c.UIA != nil {
		c.UIA.Close()
	}
	if c.Scrcpy != nil {
		c.Scrcpy.Close()
	}
}

// Tools returns the full MCP tool catalog.
func (c *Controller) Tools() []ToolDefinition {
	targetProp := map[string]any{
		"type":        "string",
		"default":     DefaultTarget,
		"description": "Target device: \"desktop:local\" (default) or \"android:<serial>\".",
	}
	return []ToolDefinition{
		{
			Name:        "list_targets",
			Description: "List controllable targets: local Windows desktop (monitors & foreground window) and any connected Android devices via adb.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "list_windows",
			Description: "List visible top-level desktop windows with hwnd, title, process, bounds, and focus state.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"include_empty": map[string]any{"type": "boolean", "default": false},
				},
			},
		},
		{
			Name:        "window_action",
			Description: "Manage a desktop window: focus, minimize, maximize, restore, close, or move_resize. Identify by hwnd or title/process substring.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"hwnd":   map[string]any{"type": "integer"},
					"window": map[string]any{"type": "string", "description": "Window title or process substring"},
					"action": map[string]any{"type": "string", "enum": []string{"focus", "minimize", "maximize", "restore", "close", "move_resize"}},
					"x":      map[string]any{"type": "integer"},
					"y":      map[string]any{"type": "integer"},
					"w":      map[string]any{"type": "integer"},
					"h":      map[string]any{"type": "integer"},
				},
				"required": []string{"action"},
			},
		},
		{
			Name:        "screenshot",
			Description: "Capture a screenshot of the desktop (full virtual screen, specific monitor, or specific window) or an Android device. Returns an image plus exact coordinate scale metadata.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target":    targetProp,
					"hwnd":      map[string]any{"type": "integer", "description": "Desktop window hwnd to capture"},
					"window":    map[string]any{"type": "string", "description": "Desktop window title/process substring"},
					"monitor":   map[string]any{"type": "integer", "description": "Monitor index (0-based)"},
					"max_width": map[string]any{"type": "integer", "default": 1280},
					"format":    map[string]any{"type": "string", "enum": []string{"jpeg", "png"}, "default": "jpeg"},
					"quality":   map[string]any{"type": "integer", "default": 82},
				},
			},
		},
		{
			Name:        "ui_tree",
			Description: "Inspect structured UI elements (names, control types, bounds, center coords, values, patterns) via Windows UI Automation on desktop:local or UIAutomator on Android. Often faster and more accurate than vision alone.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target":            targetProp,
					"hwnd":              map[string]any{"type": "integer"},
					"window":            map[string]any{"type": "string"},
					"max_nodes":         map[string]any{"type": "integer", "default": 120},
					"max_depth":         map[string]any{"type": "integer", "default": 12},
					"include_offscreen": map[string]any{"type": "boolean", "default": false},
				},
			},
		},
		{
			Name:        "click",
			Description: "Click/tap at physical screen coordinates (x, y) on desktop:local or android:<serial>.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": targetProp,
					"x":      map[string]any{"type": "number"},
					"y":      map[string]any{"type": "number"},
					"button": map[string]any{"type": "string", "enum": []string{"left", "right", "middle"}, "default": "left"},
					"count":  map[string]any{"type": "integer", "default": 1, "description": "1=single, 2=double"},
				},
				"required": []string{"x", "y"},
			},
		},
		{
			Name:        "click_element",
			Description: "Find a UI element by text/name, automation_id, or control_type and invoke/click its center (UI Automation Invoke/Toggle/Select first on desktop, falling back to mouse click; UIAutomator on Android).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target":       targetProp,
					"hwnd":         map[string]any{"type": "integer"},
					"window":       map[string]any{"type": "string"},
					"query":        map[string]any{"type": "string"},
					"auto_id":      map[string]any{"type": "string"},
					"control_type": map[string]any{"type": "string"},
					"exact":        map[string]any{"type": "boolean", "default": false},
				},
			},
		},
		{
			Name:        "drag",
			Description: "Drag on desktop or swipe on Android from (x0, y0) to (x1, y1).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target":      targetProp,
					"x0":          map[string]any{"type": "number"},
					"y0":          map[string]any{"type": "number"},
					"x1":          map[string]any{"type": "number"},
					"y1":          map[string]any{"type": "number"},
					"duration_ms": map[string]any{"type": "integer", "default": 240},
				},
				"required": []string{"x0", "y0", "x1", "y1"},
			},
		},
		{
			Name:        "scroll",
			Description: "Scroll vertically (dy) or horizontally (dx) at (x, y). On Windows desktop, positive dy scrolls up, negative scrolls down (120 = 1 notch). On Android, translates to a swipe.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": targetProp,
					"x":      map[string]any{"type": "number"},
					"y":      map[string]any{"type": "number"},
					"dx":     map[string]any{"type": "integer", "default": 0},
					"dy":     map[string]any{"type": "integer", "default": -360},
				},
			},
		},
		{
			Name:        "type_text",
			Description: "Type arbitrary UTF-8 text (including Chinese and emoji). Uses KEYEVENTF_UNICODE on desktop (or clipboard paste when paste=true), and warm scrcpy clipboard paste on Android.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target":            targetProp,
					"text":              map[string]any{"type": "string"},
					"paste":             map[string]any{"type": "boolean", "default": false},
					"restore_clipboard": map[string]any{"type": "boolean", "default": true},
				},
				"required": []string{"text"},
			},
		},
		{
			Name:        "hotkey",
			Description: "Press a key or combination such as \"ctrl+c\", \"ctrl+v\", \"ctrl+l\", \"alt+tab\", \"win+r\", \"enter\", \"esc\", \"f5\".",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": targetProp,
					"keys":   map[string]any{"type": "string"},
				},
				"required": []string{"keys"},
			},
		},
		{
			Name:        "nav",
			Description: "System navigation on Android (back, home, recents, notifications, wake, sleep).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": targetProp,
					"action": map[string]any{"type": "string", "enum": []string{"back", "home", "recents", "notifications", "wake", "sleep"}},
				},
				"required": []string{"action"},
			},
		},
		{
			Name:        "clipboard_get",
			Description: "Read current text from the local Windows clipboard.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "clipboard_set",
			Description: "Write UTF-8 text to the local Windows clipboard.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"text": map[string]any{"type": "string"},
				},
				"required": []string{"text"},
			},
		},
		{
			Name:        "launch_app",
			Description: "Launch an application by alias (desktop: notepad/记事本, calc/计算器, explorer, settings/设置, terminal, edge, chrome, code; android: wechat/微信, alipay/支付宝, camera/相机, settings/设置, etc.), executable path, or package name.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target": targetProp,
					"app":    map[string]any{"type": "string"},
					"args":   map[string]any{"type": "string", "description": "Optional launch args for desktop executables"},
				},
				"required": []string{"app"},
			},
		},
		{
			Name:        "act_and_observe",
			Description: "Execute an action (click, click_element, drag, scroll, type_text, hotkey, nav), wait until the screen changes and settles (screen-diff gated), and return the post-action screenshot in a single round-trip.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"target":      targetProp,
					"action":      map[string]any{"type": "string", "enum": []string{"click", "click_element", "drag", "scroll", "type_text", "hotkey", "nav"}},
					"params":      map[string]any{"type": "object", "description": "Arguments for the chosen action"},
					"wait_ms":     map[string]any{"type": "integer", "default": 1200},
					"hwnd":        map[string]any{"type": "integer"},
					"window":      map[string]any{"type": "string"},
					"max_width":   map[string]any{"type": "integer", "default": 1280},
					"include_ui":  map[string]any{"type": "boolean", "default": false},
					"max_nodes":   map[string]any{"type": "integer", "default": 80},
				},
				"required": []string{"action"},
			},
		},
	}
}

// CallTool dispatches one MCP tool call.
func (c *Controller) CallTool(ctx context.Context, name string, args map[string]any) ([]ToolContent, error) {
	switch name {
	case "list_targets":
		return c.toolListTargets(ctx)
	case "list_windows":
		return c.toolListWindows(args)
	case "window_action":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolWindowAction(args)
	case "screenshot":
		return c.toolScreenshot(ctx, args)
	case "ui_tree":
		return c.toolUITree(ctx, args)
	case "click":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolClick(ctx, args)
	case "click_element":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolClickElement(ctx, args)
	case "drag":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolDrag(ctx, args)
	case "scroll":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolScroll(ctx, args)
	case "type_text":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolTypeText(ctx, args)
	case "hotkey":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolHotkey(ctx, args)
	case "nav":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolNav(ctx, args)
	case "clipboard_get":
		return c.toolClipboardGet()
	case "clipboard_set":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolClipboardSet(args)
	case "launch_app":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolLaunchApp(ctx, args)
	case "act_and_observe":
		if err := c.Guard.CheckWrite(name); err != nil {
			return nil, err
		}
		return c.toolActAndObserve(ctx, args)
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func parseTarget(args map[string]any) (kind string, id string, err error) {
	raw := strings.TrimSpace(getString(args, "target"))
	if raw == "" || raw == DefaultTarget || raw == "desktop" {
		return "desktop", "local", nil
	}
	if strings.HasPrefix(raw, "android:") {
		serial := strings.TrimPrefix(raw, "android:")
		if serial == "" {
			return "android", "", nil
		}
		return "android", serial, nil
	}
	if raw == "android" {
		return "android", "", nil
	}
	return "", "", fmt.Errorf("unknown target %q (expected \"desktop:local\" or \"android:<serial>\")", raw)
}

func (c *Controller) resolveAndroidSerial(ctx context.Context, wanted string) (string, error) {
	if c.Adb == nil {
		return "", fmt.Errorf("adb not found; install Android Platform Tools (`winget install Google.PlatformTools`) or set SKYPHONE_ADB")
	}
	if wanted != "" {
		return wanted, nil
	}
	devs, err := c.Adb.ListDevices(ctx)
	if err != nil {
		return "", err
	}
	var online []string
	for _, d := range devs {
		if d.State == "device" {
			online = append(online, d.Serial)
		}
	}
	if len(online) == 1 {
		return online[0], nil
	}
	if len(online) == 0 {
		return "", fmt.Errorf("no online Android devices found")
	}
	return "", fmt.Errorf("multiple Android devices online (%s); specify target \"android:<serial>\"", strings.Join(online, ", "))
}

func (c *Controller) toolListTargets(ctx context.Context) ([]ToolContent, error) {
	var fg *desktop.WindowInfo
	if w, ok := desktop.ForegroundWindow(); ok {
		fg = &w
	}
	cx, cy := desktop.CursorPos()
	desk := map[string]any{
		"target":            DefaultTarget,
		"platform":          "windows",
		"virtual_screen":    desktop.VirtualScreen(),
		"monitors":          desktop.ListMonitors(),
		"cursor":            []int{cx, cy},
		"foreground_window": fg,
		"uia_available":     c.UIA.Available(),
	}
	var androidDevs []android.DeviceInfo
	adbStatus := "not_found"
	if c.Adb != nil {
		adbStatus = c.Adb.Path
		if devs, err := c.Adb.ListDevices(ctx); err == nil {
			androidDevs = devs
		}
	}
	scrcpyCached := false
	if p := android.CachedServerPath(); p != "" && android.VerifyServerSHA256(p) == nil {
		scrcpyCached = true
	}
	res := map[string]any{
		"desktop": desk,
		"android": map[string]any{
			"adb":           adbStatus,
			"scrcpy_cached": scrcpyCached,
			"devices":       androidDevs,
		},
	}
	return jsonText(res)
}

func (c *Controller) toolListWindows(args map[string]any) ([]ToolContent, error) {
	wins := desktop.ListWindows(getBool(args, "include_empty", false))
	return jsonText(map[string]any{"count": len(wins), "windows": wins})
}

func (c *Controller) toolWindowAction(args map[string]any) ([]ToolContent, error) {
	action := getString(args, "action")
	wi, err := desktop.FindWindow(uint64(getInt(args, "hwnd", 0)), getString(args, "window"))
	if err != nil {
		return nil, err
	}
	if err := desktop.WindowAction(wi.HWND, action, getInt(args, "x", 0), getInt(args, "y", 0), getInt(args, "w", 0), getInt(args, "h", 0)); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "action": action, "window": wi})
}

func (c *Controller) captureDesktop(args map[string]any) (*desktop.CaptureResult, error) {
	maxW := getInt(args, "max_width", 1280)
	format := getString(args, "format")
	if format == "" {
		format = "jpeg"
	}
	quality := getInt(args, "quality", 82)
	hwnd := uint64(getInt(args, "hwnd", 0))
	winQuery := getString(args, "window")
	if hwnd != 0 || winQuery != "" {
		wi, err := desktop.FindWindow(hwnd, winQuery)
		if err != nil {
			return nil, err
		}
		return desktop.CaptureRect(wi.Bounds, wi.HWND, maxW, format, quality)
	}
	if monRaw, ok := args["monitor"]; ok && monRaw != nil {
		idx := getInt(args, "monitor", 0)
		mons := desktop.ListMonitors()
		if idx < 0 || idx >= len(mons) {
			return nil, fmt.Errorf("monitor index %d out of range (0..%d)", idx, len(mons)-1)
		}
		return desktop.CaptureRect(mons[idx].Bounds, 0, maxW, format, quality)
	}
	return desktop.CaptureRect(desktop.VirtualScreen(), 0, maxW, format, quality)
}

func (c *Controller) captureAndroid(ctx context.Context, serial string, args map[string]any) (*desktop.CaptureResult, error) {
	pngBytes, err := c.Adb.ScreenshotPNG(ctx, serial)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, fmt.Errorf("decode Android screenshot: %w", err)
	}
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			rgba.Set(x-b.Min.X, y-b.Min.Y, img.At(x, y))
		}
	}
	maxW := getInt(args, "max_width", 720)
	format := getString(args, "format")
	if format == "" {
		format = "jpeg"
	}
	quality := getInt(args, "quality", 82)
	return desktop.EncodeCapture(rgba, desktop.Rect{Left: 0, Top: 0, Right: b.Dx(), Bottom: b.Dy()}, maxW, format, quality)
}

func (c *Controller) toolScreenshot(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	var capRes *desktop.CaptureResult
	label := DefaultTarget
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		label = "android:" + serial
		capRes, err = c.captureAndroid(ctx, serial, args)
		if err != nil {
			return nil, err
		}
	} else {
		capRes, err = c.captureDesktop(args)
		if err != nil {
			return nil, err
		}
	}
	meta, _ := json.Marshal(map[string]any{
		"target":      label,
		"image_size":  []int{capRes.Width, capRes.Height},
		"orig_bounds": capRes.OrigBounds,
		"scale_x":     capRes.ScaleX,
		"scale_y":     capRes.ScaleY,
		"note":        "To click a spot seen at image pixel (ix, iy), pass x = orig_bounds.left + ix * scale_x, y = orig_bounds.top + iy * scale_y.",
	})
	return []ToolContent{
		{Type: "image", Data: base64.StdEncoding.EncodeToString(capRes.Data), MimeType: capRes.MimeType},
		{Type: "text", Text: string(meta)},
	}, nil
}

func (c *Controller) toolUITree(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	maxNodes := getInt(args, "max_nodes", 120)
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		els, err := c.Adb.DumpUI(ctx, serial, maxNodes)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"target": "android:" + serial, "count": len(els), "elements": els})
	}
	var hwnd uint64
	if h := getInt(args, "hwnd", 0); h != 0 {
		hwnd = uint64(h)
	} else if q := getString(args, "window"); q != "" {
		wi, err := desktop.FindWindow(0, q)
		if err != nil {
			return nil, err
		}
		hwnd = wi.HWND
	}
	resp, err := c.UIA.Call(ctx, map[string]any{
		"op":                "tree",
		"hwnd":              hwnd,
		"max_nodes":         maxNodes,
		"max_depth":         getInt(args, "max_depth", 12),
		"include_offscreen": getBool(args, "include_offscreen", false),
	})
	if err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("UI tree error: %s", resp.Error)
	}
	return jsonText(map[string]any{"target": DefaultTarget, "hwnd": resp.HWND, "count": resp.Count, "elements": resp.Elements})
}

func (c *Controller) toolClick(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	x := int(getFloat(args, "x", 0))
	y := int(getFloat(args, "y", 0))
	if _, hasX := args["x"]; !hasX {
		return nil, fmt.Errorf("missing x")
	}
	if _, hasY := args["y"]; !hasY {
		return nil, fmt.Errorf("missing y")
	}
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		via, err := c.Scrcpy.Tap(ctx, serial, x, y)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "x": x, "y": y, "via": via})
	}
	button := getString(args, "button")
	if button == "" {
		button = "left"
	}
	count := getInt(args, "count", 1)
	if err := desktop.MouseClick(x, y, button, count); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "target": DefaultTarget, "x": x, "y": y, "button": button, "count": count})
}

func (c *Controller) toolClickElement(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	query := getString(args, "query")
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		els, err := c.Adb.DumpUI(ctx, serial, 400)
		if err != nil {
			return nil, err
		}
		el := android.FindElement(els, query)
		if el == nil {
			return nil, fmt.Errorf("no visible Android UI element matching %q", query)
		}
		via, err := c.Scrcpy.Tap(ctx, serial, el.CX, el.CY)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "label": el.Label(), "x": el.CX, "y": el.CY, "via": via})
	}
	var hwnd uint64
	if h := getInt(args, "hwnd", 0); h != 0 {
		hwnd = uint64(h)
	} else if q := getString(args, "window"); q != "" {
		wi, err := desktop.FindWindow(0, q)
		if err != nil {
			return nil, err
		}
		hwnd = wi.HWND
		_ = desktop.WindowAction(hwnd, "focus", 0, 0, 0, 0)
	}
	resp, err := c.UIA.Call(ctx, map[string]any{
		"op":           "invoke",
		"hwnd":         hwnd,
		"query":        query,
		"auto_id":      getString(args, "auto_id"),
		"control_type": getString(args, "control_type"),
		"exact":        getBool(args, "exact", false),
	})
	if err != nil {
		return nil, err
	}
	if !resp.OK || resp.Element == nil {
		return nil, fmt.Errorf("element not found: %s", resp.Error)
	}
	if resp.Invoked {
		return jsonText(map[string]any{"ok": true, "target": DefaultTarget, "method": resp.Method, "element": resp.Element})
	}
	if err := desktop.MouseClick(resp.Element.CX, resp.Element.CY, "left", 1); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "target": DefaultTarget, "method": "mouse_click", "element": resp.Element})
}

func (c *Controller) toolDrag(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	for _, k := range []string{"x0", "y0", "x1", "y1"} {
		if _, ok := args[k]; !ok {
			return nil, fmt.Errorf("missing %s", k)
		}
	}
	x0 := int(getFloat(args, "x0", 0))
	y0 := int(getFloat(args, "y0", 0))
	x1 := int(getFloat(args, "x1", 0))
	y1 := int(getFloat(args, "y1", 0))
	dur := getInt(args, "duration_ms", 240)
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		via, err := c.Scrcpy.Swipe(ctx, serial, x0, y0, x1, y1, dur)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "via": via})
	}
	if err := desktop.MouseDrag(x0, y0, x1, y1, dur); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "target": DefaultTarget})
}

func (c *Controller) toolScroll(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	dx := getInt(args, "dx", 0)
	dy := getInt(args, "dy", -360)
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		sz, err := c.Adb.ScreenSize(ctx, serial)
		if err != nil {
			return nil, err
		}
		cx, cy := sz[0]/2, sz[1]/2
		if _, ok := args["x"]; ok {
			cx = int(getFloat(args, "x", float64(cx)))
		}
		if _, ok := args["y"]; ok {
			cy = int(getFloat(args, "y", float64(cy)))
		}
		// Negative dy means scroll down -> drag finger up.
		deltaY := -dy
		if deltaY > sz[1]/3 {
			deltaY = sz[1] / 3
		} else if deltaY < -sz[1]/3 {
			deltaY = -sz[1] / 3
		}
		via, err := c.Scrcpy.Swipe(ctx, serial, cx, cy, cx+dx, cy-deltaY, 260)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "via": via})
	}
	x, y := desktop.CursorPos()
	if _, ok := args["x"]; ok {
		x = int(getFloat(args, "x", float64(x)))
	}
	if _, ok := args["y"]; ok {
		y = int(getFloat(args, "y", float64(y)))
	}
	if err := desktop.MouseScroll(x, y, dx, dy); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "target": DefaultTarget, "x": x, "y": y, "dx": dx, "dy": dy})
}

func (c *Controller) toolTypeText(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	text := getString(args, "text")
	if text == "" {
		return nil, fmt.Errorf("text must not be empty")
	}
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		fg := c.Adb.ForegroundPackage(ctx, serial)
		if err := c.Guard.CheckSensitiveTarget(fg, ""); err != nil {
			return nil, err
		}
		via, err := c.Scrcpy.TypeText(ctx, serial, text)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "chars": len([]rune(text)), "via": via})
	}
	if fg, ok := desktop.ForegroundWindow(); ok {
		if err := c.Guard.CheckSensitiveTarget(fg.Process, fg.Title); err != nil {
			return nil, err
		}
	}
	pasteRaw, pasteExplicit := args["paste"]
	paste := getBool(args, "paste", false)
	restore := getBool(args, "restore_clipboard", true)
	usePaste := paste
	if !pasteExplicit && (hasNonASCII(text) || len([]rune(text)) > 200 || strings.Contains(text, "\n")) {
		usePaste = true
	}
	_ = pasteRaw
	method := "unicode"
	if usePaste {
		method = "clipboard_paste"
		if err := desktop.TypeViaClipboardPaste(text, restore); err != nil {
			return nil, err
		}
	} else {
		if err := desktop.TypeUnicode(text); err != nil {
			return nil, err
		}
	}
	return jsonText(map[string]any{"ok": true, "target": DefaultTarget, "chars": len([]rune(text)), "method": method})
}

func (c *Controller) toolHotkey(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	keys := getString(args, "keys")
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		via, err := c.Scrcpy.PressKey(ctx, serial, keys)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "keys": keys, "via": via})
	}
	if err := desktop.SendHotkey(keys); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "target": DefaultTarget, "keys": keys})
}

func (c *Controller) toolNav(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	action := getString(args, "action")
	if kind == "desktop" {
		switch strings.ToLower(action) {
		case "back":
			return c.toolHotkey(ctx, map[string]any{"keys": "alt+left"})
		case "home":
			return c.toolHotkey(ctx, map[string]any{"keys": "win+d"})
		case "recents":
			return c.toolHotkey(ctx, map[string]any{"keys": "win+tab"})
		case "notifications":
			return c.toolHotkey(ctx, map[string]any{"keys": "win+a"})
		default:
			return nil, fmt.Errorf("nav %q is Android-only", action)
		}
	}
	serial, err := c.resolveAndroidSerial(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := c.Adb.Nav(ctx, serial, action); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "action": action})
}

func (c *Controller) toolClipboardGet() ([]ToolContent, error) {
	txt, err := desktop.ClipboardGet()
	if err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"text": txt})
}

func (c *Controller) toolClipboardSet(args map[string]any) ([]ToolContent, error) {
	txt := getString(args, "text")
	if err := desktop.ClipboardSet(txt); err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "chars": len([]rune(txt))})
}

func (c *Controller) toolLaunchApp(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	app := getString(args, "app")
	if kind == "android" {
		serial, err := c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		msg, err := c.Adb.LaunchApp(ctx, serial, app)
		if err != nil {
			return nil, err
		}
		return jsonText(map[string]any{"ok": true, "target": "android:" + serial, "message": msg})
	}
	launched, err := desktop.LaunchApp(app, getString(args, "args"))
	if err != nil {
		return nil, err
	}
	return jsonText(map[string]any{"ok": true, "target": DefaultTarget, "launched": launched})
}

func (c *Controller) toolActAndObserve(ctx context.Context, args map[string]any) ([]ToolContent, error) {
	action := getString(args, "action")
	params, _ := args["params"].(map[string]any)
	if params == nil {
		params = map[string]any{}
	}
	if _, hasTarget := params["target"]; !hasTarget {
		if t, ok := args["target"]; ok {
			params["target"] = t
		}
	}
	capArgs := map[string]any{
		"target":    args["target"],
		"hwnd":      args["hwnd"],
		"window":    args["window"],
		"max_width": getInt(args, "max_width", 1280),
		"format":    "jpeg",
	}
	kind, id, err := parseTarget(args)
	if err != nil {
		return nil, err
	}
	var beforeFP []uint8
	var serial string
	if kind == "android" {
		serial, err = c.resolveAndroidSerial(ctx, id)
		if err != nil {
			return nil, err
		}
		if b, bErr := c.captureAndroid(ctx, serial, capArgs); bErr == nil {
			beforeFP = b.Fingerprint
		}
	} else {
		if b, bErr := c.captureDesktop(capArgs); bErr == nil {
			beforeFP = b.Fingerprint
		}
	}

	var actOut []ToolContent
	switch action {
	case "click", "click_element", "drag", "scroll", "type_text", "hotkey", "nav":
		actOut, err = c.CallTool(ctx, action, params)
	default:
		return nil, fmt.Errorf("unsupported act_and_observe action %q", action)
	}
	if err != nil {
		return nil, err
	}

	waitMs := getInt(args, "wait_ms", 1200)
	if waitMs < 150 {
		waitMs = 150
	}
	if waitMs > 5000 {
		waitMs = 5000
	}
	deadline := time.Now().Add(time.Duration(waitMs) * time.Millisecond)
	var latest *desktop.CaptureResult
	changed := false
	lastFP := beforeFP
	stableSince := time.Time{}

	for {
		time.Sleep(60 * time.Millisecond)
		var cur *desktop.CaptureResult
		if kind == "android" {
			cur, err = c.captureAndroid(ctx, serial, capArgs)
		} else {
			cur, err = c.captureDesktop(capArgs)
		}
		if err == nil && cur != nil {
			latest = cur
			if len(beforeFP) > 0 && !changed {
				if desktop.FrameChanged(beforeFP, cur.Fingerprint) {
					changed = true
					stableSince = time.Now()
				}
			} else if changed && len(lastFP) > 0 {
				if !desktop.FrameChanged(lastFP, cur.Fingerprint) {
					if time.Since(stableSince) >= 150*time.Millisecond {
						break
					}
				} else {
					stableSince = time.Now()
				}
			}
			lastFP = cur.Fingerprint
		}
		if time.Now().After(deadline) {
			break
		}
	}

	out := append([]ToolContent(nil), actOut...)
	if latest != nil {
		label := DefaultTarget
		if kind == "android" {
			label = "android:" + serial
		}
		meta, _ := json.Marshal(map[string]any{
			"observed_target": label,
			"screen_changed":  changed,
			"image_size":      []int{latest.Width, latest.Height},
			"orig_bounds":     latest.OrigBounds,
			"scale_x":         latest.ScaleX,
			"scale_y":         latest.ScaleY,
		})
		out = append(out,
			ToolContent{Type: "image", Data: base64.StdEncoding.EncodeToString(latest.Data), MimeType: latest.MimeType},
			ToolContent{Type: "text", Text: string(meta)},
		)
	}
	if getBool(args, "include_ui", false) {
		uiArgs := map[string]any{
			"target":    args["target"],
			"hwnd":      args["hwnd"],
			"window":    args["window"],
			"max_nodes": getInt(args, "max_nodes", 80),
		}
		if uiOut, uErr := c.toolUITree(ctx, uiArgs); uErr == nil {
			out = append(out, uiOut...)
		}
	}
	return out, nil
}

func hasNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

func jsonText(v any) ([]ToolContent, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return []ToolContent{{Type: "text", Text: string(b)}}, nil
}

func getString(m map[string]any, k string) string {
	v, ok := m[k]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func getFloat(m map[string]any, k string, def float64) float64 {
	v, ok := m[k]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case json.Number:
		if f, err := n.Float64(); err == nil {
			return f
		}
	}
	return def
}

func getInt(m map[string]any, k string, def int) int {
	v, ok := m[k]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	}
	return def
}

func getBool(m map[string]any, k string, def bool) bool {
	v, ok := m[k]
	if !ok || v == nil {
		return def
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}
