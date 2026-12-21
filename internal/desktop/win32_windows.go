//go:build windows

package desktop

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	shcore   = syscall.NewLazyDLL("shcore.dll")

	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	procSetProcessDpiAwareness        = shcore.NewProc("SetProcessDpiAwareness")
	procGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	procEnumDisplayMonitors           = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procEnumWindows                   = user32.NewProc("EnumWindows")
	procIsWindowVisible               = user32.NewProc("IsWindowVisible")
	procIsIconic                      = user32.NewProc("IsIconic")
	procIsZoomed                      = user32.NewProc("IsZoomed")
	procGetWindowTextW                = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW          = user32.NewProc("GetWindowTextLengthW")
	procGetClassNameW                 = user32.NewProc("GetClassNameW")
	procGetWindowRect                 = user32.NewProc("GetWindowRect")
	procGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procMoveWindow                    = user32.NewProc("MoveWindow")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procGetWindowThreadProcessId      = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput             = user32.NewProc("AttachThreadInput")
	procBringWindowToTop              = user32.NewProc("BringWindowToTop")
	procGetDC                         = user32.NewProc("GetDC")
	procReleaseDC                     = user32.NewProc("ReleaseDC")
	procPrintWindow                   = user32.NewProc("PrintWindow")
	procSendInput                     = user32.NewProc("SendInput")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procOpenClipboard                 = user32.NewProc("OpenClipboard")
	procCloseClipboard                = user32.NewProc("CloseClipboard")
	procEmptyClipboard                = user32.NewProc("EmptyClipboard")
	procGetClipboardData              = user32.NewProc("GetClipboardData")
	procSetClipboardData              = user32.NewProc("SetClipboardData")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procBitBlt             = gdi32.NewProc("BitBlt")
	procGdiFlush           = gdi32.NewProc("GdiFlush")

	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procGetCurrentThreadId         = kernel32.NewProc("GetCurrentThreadId")
	procGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")

	procShellExecuteW = shell32.NewProc("ShellExecuteW")

	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	srccopy    = 0x00CC0020
	captureBlt = 0x40000000
	biRGB      = 0
	dibRGB     = 0

	pwRenderFullContent = 0x00000002

	dwmExtendedFrameBounds = 9
	dwmCloaked             = 14

	processQueryLimitedInformation = 0x1000

	swRestore  = 9
	swMinimize = 6
	swMaximize = 3
	wmClose    = 0x0010

	inputMouse    = 0
	inputKeyboard = 1

	mouseEventMove        = 0x0001
	mouseEventLeftDown    = 0x0002
	mouseEventLeftUp      = 0x0004
	mouseEventRightDown   = 0x0008
	mouseEventRightUp     = 0x0010
	mouseEventMiddleDown  = 0x0020
	mouseEventMiddleUp    = 0x0040
	mouseEventWheel       = 0x0800
	mouseEventHWheel      = 0x1000
	mouseEventVirtualDesk = 0x4000
	mouseEventAbsolute    = 0x8000

	keyEventExtendedKey = 0x0001
	keyEventKeyUp       = 0x0002
	keyEventUnicode     = 0x0004

	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type monitorInfoStruct struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// mouseInput matches Win32 INPUT (40 bytes on amd64).
type mouseInput struct {
	Type        uint32
	_pad0       uint32
	DX          int32
	DY          int32
	MouseData   uint32
	DwFlags     uint32
	Time        uint32
	_pad1       uint32
	DwExtraInfo uintptr
}

// keybdInput matches Win32 INPUT (40 bytes on amd64).
type keybdInput struct {
	Type        uint32
	_pad0       uint32
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	_pad1       uint32
	DwExtraInfo uintptr
	_pad2       uint64
}

// InitDPI enables Per-Monitor V2 DPI awareness so coordinates match physical pixels 1:1.
func InitDPI() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		const dpiAwarePerMonitorV2 = ^uintptr(3) // -4
		r, _, _ := procSetProcessDpiAwarenessContext.Call(dpiAwarePerMonitorV2)
		if r != 0 {
			return
		}
	}
	if procSetProcessDpiAwareness.Find() == nil {
		r, _, _ := procSetProcessDpiAwareness.Call(2)
		if r == 0 {
			return
		}
	}
	_, _, _ = procSetProcessDPIAware.Call()
}

// VirtualScreen returns the bounding rect covering all monitors.
func VirtualScreen() Rect {
	x, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	y, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	ix, iy := int(int32(x)), int(int32(y))
	return Rect{Left: ix, Top: iy, Right: ix + int(int32(w)), Bottom: iy + int(int32(h))}
}

// CursorPos returns the current cursor position in physical pixels.
func CursorPos() (int, int) {
	var p winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return int(p.X), int(p.Y)
}

// ListMonitors enumerates connected monitors in physical pixel coordinates.
func ListMonitors() []MonitorInfo {
	var mons []MonitorInfo
	cb := syscall.NewCallback(func(hMon uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr {
		var mi monitorInfoStruct
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		r, _, _ := procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
		if r != 0 {
			mons = append(mons, MonitorInfo{
				Index:   len(mons),
				Primary: (mi.DwFlags & 1) != 0,
				Bounds:  Rect{int(mi.RcMonitor.Left), int(mi.RcMonitor.Top), int(mi.RcMonitor.Right), int(mi.RcMonitor.Bottom)},
				Work:    Rect{int(mi.RcWork.Left), int(mi.RcWork.Top), int(mi.RcWork.Right), int(mi.RcWork.Bottom)},
			})
		}
		return 1
	})
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, cb, 0)
	return mons
}

// ForegroundWindow returns metadata for the currently focused top-level window.
func ForegroundWindow() (WindowInfo, bool) {
	h, _, _ := procGetForegroundWindow.Call()
	if h == 0 {
		return WindowInfo{}, false
	}
	return readWindowInfo(h, h), true
}

// ListWindows enumerates visible, non-cloaked top-level desktop windows.
func ListWindows(includeEmptyTitle bool) []WindowInfo {
	fg, _, _ := procGetForegroundWindow.Call()
	var wins []WindowInfo
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var cloaked uint32
		r, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmCloaked, uintptr(unsafe.Pointer(&cloaked)), 4)
		if r == 0 && cloaked != 0 {
			return 1
		}
		wi := readWindowInfo(hwnd, fg)
		if !includeEmptyTitle && strings.TrimSpace(wi.Title) == "" {
			return 1
		}
		if wi.Bounds.Width() <= 0 || wi.Bounds.Height() <= 0 {
			if !wi.Minimized {
				return 1
			}
		}
		wins = append(wins, wi)
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return wins
}

// FindWindow locates a window by hwnd or case-insensitive title/process substring.
func FindWindow(hwnd uint64, query string) (WindowInfo, error) {
	wins := ListWindows(true)
	if hwnd != 0 {
		for _, w := range wins {
			if w.HWND == hwnd {
				return w, nil
			}
		}
		return WindowInfo{}, fmt.Errorf("window hwnd %d not found", hwnd)
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		if fg, ok := ForegroundWindow(); ok {
			return fg, nil
		}
		return WindowInfo{}, fmt.Errorf("no foreground window found")
	}
	// Exact title/process first, then substring.
	for _, w := range wins {
		if strings.ToLower(w.Title) == q || strings.ToLower(w.Process) == q {
			return w, nil
		}
	}
	for _, w := range wins {
		if strings.Contains(strings.ToLower(w.Title), q) || strings.Contains(strings.ToLower(w.Process), q) {
			return w, nil
		}
	}
	return WindowInfo{}, fmt.Errorf("no visible window matching %q", query)
}

func readWindowInfo(hwnd, fg uintptr) WindowInfo {
	titleLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
	title := ""
	if titleLen > 0 {
		buf := make([]uint16, titleLen+2)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			title = syscall.UTF16ToString(buf[:n])
		}
	}
	classBuf := make([]uint16, 256)
	cn, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&classBuf[0])), uintptr(len(classBuf)))
	className := ""
	if cn > 0 {
		className = syscall.UTF16ToString(classBuf[:cn])
	}
	bounds := getWindowVisualRect(hwnd)
	iconic, _, _ := procIsIconic.Call(hwnd)
	zoomed, _, _ := procIsZoomed.Call(hwnd)
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	procName := processBaseName(pid)
	return WindowInfo{
		HWND:      uint64(hwnd),
		Title:     title,
		Process:   procName,
		Class:     className,
		Bounds:    bounds,
		Minimized: iconic != 0,
		Maximized: zoomed != 0,
		Focused:   hwnd == fg,
	}
}

func getWindowVisualRect(hwnd uintptr) Rect {
	var wr winRect
	r, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmExtendedFrameBounds, uintptr(unsafe.Pointer(&wr)), uintptr(unsafe.Sizeof(wr)))
	if r != 0 {
		_, _, _ = procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	}
	return Rect{int(wr.Left), int(wr.Top), int(wr.Right), int(wr.Bottom)}
}

func processBaseName(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 1024)
	sz := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)))
	if r == 0 || sz == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:sz]))
}

// WindowAction manipulates a top-level window (focus, minimize, maximize, restore, close, move_resize).
func WindowAction(hwnd uint64, action string, x, y, w, h int) error {
	target := uintptr(hwnd)
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "focus", "activate":
		iconic, _, _ := procIsIconic.Call(target)
		if iconic != 0 {
			_, _, _ = procShowWindow.Call(target, swRestore)
		}
		fg, _, _ := procGetForegroundWindow.Call()
		fgTid, _, _ := procGetWindowThreadProcessId.Call(fg, 0)
		curTid, _, _ := procGetCurrentThreadId.Call()
		attached := false
		if fgTid != 0 && fgTid != curTid {
			r, _, _ := procAttachThreadInput.Call(curTid, fgTid, 1)
			attached = r != 0
		}
		_, _, _ = procBringWindowToTop.Call(target)
		r, _, _ := procSetForegroundWindow.Call(target)
		if attached {
			_, _, _ = procAttachThreadInput.Call(curTid, fgTid, 0)
		}
		if r == 0 {
			// Tap Alt once to relax foreground lock on stubborn Windows builds, then retry.
			_ = SendHotkey("alt")
			_, _, _ = procSetForegroundWindow.Call(target)
		}
		return nil
	case "minimize":
		_, _, _ = procShowWindow.Call(target, swMinimize)
		return nil
	case "maximize":
		_, _, _ = procShowWindow.Call(target, swMaximize)
		return nil
	case "restore":
		_, _, _ = procShowWindow.Call(target, swRestore)
		return nil
	case "close":
		_, _, _ = procPostMessageW.Call(target, wmClose, 0, 0)
		return nil
	case "move_resize":
		if w <= 0 || h <= 0 {
			return fmt.Errorf("move_resize requires positive w and h")
		}
		_, _, _ = procMoveWindow.Call(target, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
		return nil
	default:
		return fmt.Errorf("unknown window action %q", action)
	}
}

type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors uint32
}

// CaptureRect captures a screen region (or a specific window using PrintWindow fallback)
// using a top-down CreateDIBSection for zero-copy speed and remote-desktop compatibility.
func CaptureRect(bounds Rect, hwnd uint64, maxWidth int, format string, quality int) (*CaptureResult, error) {
	w, h := bounds.Width(), bounds.Height()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid capture bounds %+v", bounds)
	}
	screenDC, _, err := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC(0) failed: %v", err)
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, err := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed: %v", err)
	}
	defer procDeleteDC.Call(memDC)

	bi := bitmapInfo{
		BmiHeader: bitmapInfoHeader{
			BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			BiWidth:       int32(w),
			BiHeight:      -int32(h), // top-down DIB
			BiPlanes:      1,
			BiBitCount:    32,
			BiCompression: biRGB,
		},
	}
	var bits unsafe.Pointer
	dib, _, err := procCreateDIBSection.Call(screenDC, uintptr(unsafe.Pointer(&bi)), dibRGB, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return nil, fmt.Errorf("CreateDIBSection failed: %v", err)
	}
	defer procDeleteObject.Call(dib)

	old, _, _ := procSelectObject.Call(memDC, dib)
	defer procSelectObject.Call(memDC, old)

	captured := false
	if hwnd != 0 {
		r, _, _ := procPrintWindow.Call(uintptr(hwnd), memDC, pwRenderFullContent)
		captured = r != 0
	}
	if !captured {
		r, _, bErr := procBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC, uintptr(bounds.Left), uintptr(bounds.Top), srccopy|captureBlt)
		if r == 0 {
			return nil, fmt.Errorf("BitBlt failed (screen may be locked or Session 0): %v", bErr)
		}
	}
	_, _, _ = procGdiFlush.Call()

	src := unsafe.Slice((*byte)(bits), w*h*4)
	raw := image.NewRGBA(image.Rect(0, 0, w, h))
	dst := raw.Pix
	// Convert BGRA -> RGBA and force opaque alpha.
	for i := 0; i < len(src); i += 4 {
		dst[i] = src[i+2]
		dst[i+1] = src[i+1]
		dst[i+2] = src[i]
		dst[i+3] = 255
	}
	return EncodeCapture(raw, bounds, maxWidth, format, quality)
}

func sendMouseInputs(inputs []mouseInput) error {
	if len(inputs) == 0 {
		return nil
	}
	sz := unsafe.Sizeof(mouseInput{})
	sent, _, err := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), sz)
	if sent == 0 {
		return fmt.Errorf("SendInput(mouse) failed: %v", err)
	}
	return nil
}

func sendKeyInputs(inputs []keybdInput) error {
	if len(inputs) == 0 {
		return nil
	}
	sz := unsafe.Sizeof(keybdInput{})
	sent, _, err := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), sz)
	if sent == 0 {
		return fmt.Errorf("SendInput(keyboard) failed: %v", err)
	}
	return nil
}

func mouseMoveEvent(x, y int) mouseInput {
	vs := VirtualScreen()
	nx, ny := MapVirtualDesktop(x, y, vs.Left, vs.Top, vs.Width(), vs.Height())
	return mouseInput{
		Type:    inputMouse,
		DX:      nx,
		DY:      ny,
		DwFlags: mouseEventMove | mouseEventAbsolute | mouseEventVirtualDesk,
	}
}

// MouseMove moves the cursor to physical pixel coordinates (x, y).
func MouseMove(x, y int) error {
	return sendMouseInputs([]mouseInput{mouseMoveEvent(x, y)})
}

// MouseClick performs a left/right/middle single or double click at (x, y).
func MouseClick(x, y int, button string, count int) error {
	if count < 1 {
		count = 1
	}
	if count > 3 {
		count = 3
	}
	var downFlag, upFlag uint32
	switch strings.ToLower(strings.TrimSpace(button)) {
	case "", "left":
		downFlag, upFlag = mouseEventLeftDown, mouseEventLeftUp
	case "right":
		downFlag, upFlag = mouseEventRightDown, mouseEventRightUp
	case "middle":
		downFlag, upFlag = mouseEventMiddleDown, mouseEventMiddleUp
	default:
		return fmt.Errorf("unknown mouse button %q (expected left, right, middle)", button)
	}
	mv := mouseMoveEvent(x, y)
	if err := sendMouseInputs([]mouseInput{mv}); err != nil {
		return err
	}
	time.Sleep(15 * time.Millisecond)
	for i := 0; i < count; i++ {
		if err := sendMouseInputs([]mouseInput{
			{Type: inputMouse, DwFlags: downFlag},
			{Type: inputMouse, DwFlags: upFlag},
		}); err != nil {
			return err
		}
		if i+1 < count {
			time.Sleep(55 * time.Millisecond)
		}
	}
	return nil
}

// MouseDrag performs a smooth drag from (x0,y0) to (x1,y1).
func MouseDrag(x0, y0, x1, y1, durationMs int) error {
	if durationMs < 60 {
		durationMs = 200
	}
	if durationMs > 3000 {
		durationMs = 3000
	}
	if err := sendMouseInputs([]mouseInput{mouseMoveEvent(x0, y0)}); err != nil {
		return err
	}
	time.Sleep(20 * time.Millisecond)
	if err := sendMouseInputs([]mouseInput{{Type: inputMouse, DwFlags: mouseEventLeftDown}}); err != nil {
		return err
	}
	steps := durationMs / 16
	if steps < 4 {
		steps = 4
	}
	stepDelay := time.Duration(durationMs/steps) * time.Millisecond
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		cx := x0 + int(float64(x1-x0)*t)
		cy := y0 + int(float64(y1-y0)*t)
		if err := sendMouseInputs([]mouseInput{mouseMoveEvent(cx, cy)}); err != nil {
			_ = sendMouseInputs([]mouseInput{{Type: inputMouse, DwFlags: mouseEventLeftUp}})
			return err
		}
		time.Sleep(stepDelay)
	}
	return sendMouseInputs([]mouseInput{{Type: inputMouse, DwFlags: mouseEventLeftUp}})
}

// MouseScroll scrolls vertically (dy) and/or horizontally (dx) at (x, y).
// Positive dy scrolls up; negative dy scrolls down (120 = 1 notch).
func MouseScroll(x, y, dx, dy int) error {
	if err := MouseMove(x, y); err != nil {
		return err
	}
	var inputs []mouseInput
	if dy != 0 {
		inputs = append(inputs, mouseInput{
			Type:      inputMouse,
			MouseData: uint32(int32(dy)),
			DwFlags:   mouseEventWheel,
		})
	}
	if dx != 0 {
		inputs = append(inputs, mouseInput{
			Type:      inputMouse,
			MouseData: uint32(int32(dx)),
			DwFlags:   mouseEventHWheel,
		})
	}
	return sendMouseInputs(inputs)
}

// TypeUnicode injects arbitrary UTF-8 text (including Chinese & emoji) via KEYEVENTF_UNICODE.
func TypeUnicode(text string) error {
	if text == "" {
		return nil
	}
	units := utf16.Encode([]rune(text))
	const chunk = 64
	for i := 0; i < len(units); i += chunk {
		end := i + chunk
		if end > len(units) {
			end = len(units)
		}
		batch := make([]keybdInput, 0, (end-i)*2)
		for _, u := range units[i:end] {
			batch = append(batch,
				keybdInput{Type: inputKeyboard, WScan: u, DwFlags: keyEventUnicode},
				keybdInput{Type: inputKeyboard, WScan: u, DwFlags: keyEventUnicode | keyEventKeyUp},
			)
		}
		if err := sendKeyInputs(batch); err != nil {
			return err
		}
	}
	return nil
}

// SendHotkey presses and releases a key or key combination, guaranteeing modifiers are released.
func SendHotkey(combo string) error {
	mods, mainKey, err := ParseHotkey(combo)
	if err != nil {
		return err
	}
	var events []keybdInput
	for _, m := range mods {
		fl := uint32(0)
		if m.Extended {
			fl |= keyEventExtendedKey
		}
		events = append(events, keybdInput{Type: inputKeyboard, WVk: m.VK, DwFlags: fl})
	}
	mfl := uint32(0)
	if mainKey.Extended {
		mfl |= keyEventExtendedKey
	}
	events = append(events, keybdInput{Type: inputKeyboard, WVk: mainKey.VK, DwFlags: mfl})
	events = append(events, keybdInput{Type: inputKeyboard, WVk: mainKey.VK, DwFlags: mfl | keyEventKeyUp})
	for i := len(mods) - 1; i >= 0; i-- {
		fl := uint32(keyEventKeyUp)
		if mods[i].Extended {
			fl |= keyEventExtendedKey
		}
		events = append(events, keybdInput{Type: inputKeyboard, WVk: mods[i].VK, DwFlags: fl})
	}
	return sendKeyInputs(events)
}

func openClipboardRetry() error {
	var lastErr error
	for i := 0; i < 8; i++ {
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		lastErr = err
		time.Sleep(15 * time.Millisecond)
	}
	return fmt.Errorf("OpenClipboard failed: %v", lastErr)
}

// ClipboardGet reads UTF-16 text from the Windows clipboard.
func ClipboardGet() (string, error) {
	if err := openClipboardRetry(); err != nil {
		return "", err
	}
	defer procCloseClipboard.Call()
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil
	}
	ptr, _, err := procGlobalLock.Call(h)
	if ptr == 0 {
		return "", fmt.Errorf("GlobalLock failed: %v", err)
	}
	defer procGlobalUnlock.Call(h)
	var units []uint16
	const maxUnits = 1 << 20
	for i := 0; i < maxUnits; i++ {
		u := *(*uint16)(unsafe.Add(unsafe.Pointer(ptr), uintptr(i)*2))
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units)), nil
}

// ClipboardSet writes UTF-8 text into the Windows clipboard as CF_UNICODETEXT.
func ClipboardSet(text string) error {
	if err := openClipboardRetry(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("EmptyClipboard failed: %v", err)
	}
	units := append(utf16.Encode([]rune(text)), 0)
	byteLen := uintptr(len(units) * 2)
	hMem, _, err := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc failed: %v", err)
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock failed: %v", err)
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), len(units))
	copy(dst, units)
	_, _, _ = procGlobalUnlock.Call(hMem)
	if r, _, sErr := procSetClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		_, _, _ = procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData failed: %v", sErr)
	}
	return nil
}

// TypeViaClipboardPaste temporarily sets the clipboard, pastes with Ctrl+V, and optionally restores it.
func TypeViaClipboardPaste(text string, restore bool) error {
	var prev string
	hadPrev := false
	if restore {
		if p, err := ClipboardGet(); err == nil {
			prev = p
			hadPrev = true
		}
	}
	if err := ClipboardSet(text); err != nil {
		return err
	}
	time.Sleep(30 * time.Millisecond)
	err := SendHotkey("ctrl+v")
	if hadPrev {
		go func() {
			time.Sleep(260 * time.Millisecond)
			_ = ClipboardSet(prev)
		}()
	}
	return err
}

var desktopAliases = map[string]string{
	"notepad":    "notepad.exe",
	"记事本":        "notepad.exe",
	"calc":       "calc.exe",
	"calculator": "calc.exe",
	"计算器":        "calc.exe",
	"explorer":   "explorer.exe",
	"文件管理器":      "explorer.exe",
	"资源管理器":      "explorer.exe",
	"paint":      "mspaint.exe",
	"画图":         "mspaint.exe",
	"settings":   "ms-settings:",
	"设置":         "ms-settings:",
	"terminal":   "wt.exe",
	"终端":         "wt.exe",
	"cmd":        "cmd.exe",
	"powershell": "powershell.exe",
	"edge":       "msedge.exe",
	"chrome":     "chrome.exe",
	"code":       "code.cmd",
	"vscode":     "code.cmd",
	"taskmgr":    "taskmgr.exe",
	"任务管理器":      "taskmgr.exe",
}

// LaunchApp launches a desktop app alias, executable path, or ms-settings: URI via ShellExecuteW (no shell string eval).
func LaunchApp(app, args string) (string, error) {
	q := strings.TrimSpace(app)
	if q == "" {
		return "", fmt.Errorf("app must not be empty")
	}
	target := q
	if alias, ok := desktopAliases[strings.ToLower(q)]; ok {
		target = alias
	}
	verbPtr, _ := syscall.UTF16PtrFromString("open")
	filePtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return "", err
	}
	var argsPtr *uint16
	if args != "" {
		argsPtr, err = syscall.UTF16PtrFromString(args)
		if err != nil {
			return "", err
		}
	}
	r, _, _ := procShellExecuteW.Call(0, uintptr(unsafe.Pointer(verbPtr)), uintptr(unsafe.Pointer(filePtr)), uintptr(unsafe.Pointer(argsPtr)), 0, 1)
	if r <= 32 {
		// Fallback check for absolute file missing / app not installed.
		if _, stErr := os.Stat(target); stErr != nil && !strings.Contains(target, ":") && !strings.Contains(target, `\`) {
			return "", fmt.Errorf("ShellExecuteW failed (code %d) launching %q", r, target)
		}
		return "", fmt.Errorf("ShellExecuteW failed (code %d) launching %q", r, target)
	}
	return target, nil
}
