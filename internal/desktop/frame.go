package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

const (
	DiffW = 128
	DiffH = 72
)

// Rect represents a rectangle in physical screen coordinates.
type Rect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

func (r Rect) Width() int  { return r.Right - r.Left }
func (r Rect) Height() int { return r.Bottom - r.Top }
func (r Rect) Center() (int, int) {
	return (r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2
}

// MonitorInfo describes a physical display monitor.
type MonitorInfo struct {
	Index   int  `json:"index"`
	Primary bool `json:"primary"`
	Bounds  Rect `json:"bounds"`
	Work    Rect `json:"work_area"`
}

// WindowInfo describes a top-level desktop window.
type WindowInfo struct {
	HWND      uint64 `json:"hwnd"`
	Title     string `json:"title"`
	Process   string `json:"process"`
	Class     string `json:"class"`
	Bounds    Rect   `json:"bounds"`
	Minimized bool   `json:"minimized"`
	Maximized bool   `json:"maximized"`
	Focused   bool   `json:"focused"`
}

// CaptureResult holds an encoded screenshot plus its coordinate mapping metadata.
type CaptureResult struct {
	Data        []byte  `json:"-"`
	MimeType    string  `json:"mime_type"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	OrigBounds  Rect    `json:"orig_bounds"`
	ScaleX      float64 `json:"scale_x"`
	ScaleY      float64 `json:"scale_y"`
	Fingerprint []uint8 `json:"-"`
}

// MapVirtualDesktop converts a physical pixel coordinate into SendInput absolute virtual-desk space [0, 65535].
func MapVirtualDesktop(x, y, vx, vy, vw, vh int) (int32, int32) {
	if vw <= 1 {
		vw = 2
	}
	if vh <= 1 {
		vh = 2
	}
	nx := math.Round(float64(x-vx) * 65535.0 / float64(vw-1))
	ny := math.Round(float64(y-vy) * 65535.0 / float64(vh-1))
	if nx < 0 {
		nx = 0
	} else if nx > 65535 {
		nx = 65535
	}
	if ny < 0 {
		ny = 0
	} else if ny > 65535 {
		ny = 65535
	}
	return int32(nx), int32(ny)
}

// GrayFingerprint downsamples an RGBA image to a fixed DiffW x DiffH luminance grid for fast screen-diff checks.
func GrayFingerprint(img *image.RGBA) []uint8 {
	out := make([]uint8, DiffW*DiffH)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return out
	}
	for gy := 0; gy < DiffH; gy++ {
		sy := b.Min.Y + (gy*h)/DiffH
		rowOff := (sy - b.Min.Y) * img.Stride
		for gx := 0; gx < DiffW; gx++ {
			sx := b.Min.X + (gx*w)/DiffW
			off := rowOff + (sx-b.Min.X)*4
			r := uint32(img.Pix[off])
			g := uint32(img.Pix[off+1])
			bl := uint32(img.Pix[off+2])
			out[gy*DiffW+gx] = uint8((r*299 + g*587 + bl*114) / 1000)
		}
	}
	return out
}

// FrameChanged reports whether two fingerprints differ meaningfully (catches both
// full-screen transitions via MAD and tiny edits like typing a few characters via local diff).
func FrameChanged(a, b []uint8) bool {
	if len(a) == 0 || len(a) != len(b) {
		return false
	}
	var sum uint64
	changedCells := 0
	for i := range a {
		var d uint8
		if a[i] > b[i] {
			d = a[i] - b[i]
		} else {
			d = b[i] - a[i]
		}
		sum += uint64(d)
		if d >= 14 {
			changedCells++
		}
	}
	mad := float64(sum) / float64(len(a))
	return mad >= 1.2 || changedCells >= 2
}

// FrameMAD computes mean absolute pixel difference between two equal-length fingerprints.
func FrameMAD(a, b []uint8) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var sum uint64
	for i := range a {
		if a[i] > b[i] {
			sum += uint64(a[i] - b[i])
		} else {
			sum += uint64(b[i] - a[i])
		}
	}
	return float64(sum) / float64(len(a))
}

// ResizeRGBA scales src down so width <= maxWidth (preserving aspect ratio) using fast area/bilinear sampling.
func ResizeRGBA(src *image.RGBA, maxWidth int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if maxWidth <= 0 || sw <= maxWidth || sw <= 0 || sh <= 0 {
		return src
	}
	dw := maxWidth
	dh := int(math.Round(float64(sh) * float64(dw) / float64(sw)))
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	sxScale := float64(sw) / float64(dw)
	syScale := float64(sh) / float64(dh)
	for dy := 0; dy < dh; dy++ {
		y0 := int(float64(dy) * syScale)
		y1 := int(math.Ceil(float64(dy+1) * syScale))
		if y1 > sh {
			y1 = sh
		}
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := 0; dx < dw; dx++ {
			x0 := int(float64(dx) * sxScale)
			x1 := int(math.Ceil(float64(dx+1) * sxScale))
			if x1 > sw {
				x1 = sw
			}
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, b, count uint32
			for y := y0; y < y1; y++ {
				row := y * src.Stride
				for x := x0; x < x1; x++ {
					off := row + x*4
					r += uint32(src.Pix[off])
					g += uint32(src.Pix[off+1])
					b += uint32(src.Pix[off+2])
					count++
				}
			}
			if count == 0 {
				continue
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8(r / count),
				G: uint8(g / count),
				B: uint8(b / count),
				A: 255,
			})
		}
	}
	return dst
}

// EncodeCapture encodes an RGBA screenshot to JPEG or PNG with coordinate scale factors.
func EncodeCapture(raw *image.RGBA, origBounds Rect, maxWidth int, format string, quality int) (*CaptureResult, error) {
	fp := GrayFingerprint(raw)
	scaled := ResizeRGBA(raw, maxWidth)
	sb := scaled.Bounds()
	dw, dh := sb.Dx(), sb.Dy()
	var buf bytes.Buffer
	mime := "image/jpeg"
	if strings.EqualFold(format, "png") {
		mime = "image/png"
		if err := png.Encode(&buf, scaled); err != nil {
			return nil, err
		}
	} else {
		if quality < 30 || quality > 100 {
			quality = 82
		}
		if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: quality}); err != nil {
			return nil, err
		}
	}
	sx := float64(origBounds.Width()) / float64(maxInt(dw, 1))
	sy := float64(origBounds.Height()) / float64(maxInt(dh, 1))
	return &CaptureResult{
		Data:        buf.Bytes(),
		MimeType:    mime,
		Width:       dw,
		Height:      dh,
		OrigBounds:  origBounds,
		ScaleX:      sx,
		ScaleY:      sy,
		Fingerprint: fp,
	}, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// KeyStroke represents a single Win32 virtual key code.
type KeyStroke struct {
	VK       uint16
	Extended bool
}

// ParseHotkey parses combos like "ctrl+shift+s", "alt+tab", "win+r", "enter", "f5".
func ParseHotkey(combo string) (modifiers []KeyStroke, mainKey KeyStroke, err error) {
	raw := strings.TrimSpace(combo)
	if raw == "" {
		return nil, KeyStroke{}, fmt.Errorf("empty key/hotkey")
	}
	parts := strings.Split(raw, "+")
	if len(parts) == 1 && raw == "+" {
		parts = []string{"plus"}
	}
	for i, p := range parts {
		tok := strings.ToLower(strings.TrimSpace(p))
		if tok == "" {
			return nil, KeyStroke{}, fmt.Errorf("invalid hotkey %q", combo)
		}
		isLast := i == len(parts)-1
		if !isLast {
			mod, ok := lookupModifier(tok)
			if !ok {
				return nil, KeyStroke{}, fmt.Errorf("unknown modifier %q in hotkey %q", tok, combo)
			}
			modifiers = append(modifiers, mod)
			continue
		}
		k, ok := lookupKey(tok)
		if !ok {
			return nil, KeyStroke{}, fmt.Errorf("unknown key %q in hotkey %q", tok, combo)
		}
		mainKey = k
	}
	return modifiers, mainKey, nil
}

func lookupModifier(tok string) (KeyStroke, bool) {
	switch tok {
	case "ctrl", "control", "lctrl":
		return KeyStroke{VK: 0x11}, true
	case "rctrl":
		return KeyStroke{VK: 0xA3, Extended: true}, true
	case "shift", "lshift":
		return KeyStroke{VK: 0x10}, true
	case "rshift":
		return KeyStroke{VK: 0xA1}, true
	case "alt", "lalt", "menu":
		return KeyStroke{VK: 0x12}, true
	case "ralt", "altgr":
		return KeyStroke{VK: 0xA5, Extended: true}, true
	case "win", "windows", "meta", "super", "cmd", "lwin":
		return KeyStroke{VK: 0x5B, Extended: true}, true
	case "rwin":
		return KeyStroke{VK: 0x5C, Extended: true}, true
	default:
		return KeyStroke{}, false
	}
}

func lookupKey(tok string) (KeyStroke, bool) {
	if m, ok := lookupModifier(tok); ok {
		return m, true
	}
	if len(tok) == 1 {
		c := tok[0]
		if c >= 'a' && c <= 'z' {
			return KeyStroke{VK: uint16(c - 'a' + 'A')}, true
		}
		if c >= '0' && c <= '9' {
			return KeyStroke{VK: uint16(c)}, true
		}
	}
	named := map[string]KeyStroke{
		"enter":       {VK: 0x0D},
		"return":      {VK: 0x0D},
		"tab":         {VK: 0x09},
		"space":       {VK: 0x20},
		"backspace":   {VK: 0x08},
		"bs":          {VK: 0x08},
		"esc":         {VK: 0x1B},
		"escape":      {VK: 0x1B},
		"delete":      {VK: 0x2E, Extended: true},
		"del":         {VK: 0x2E, Extended: true},
		"insert":      {VK: 0x2D, Extended: true},
		"ins":         {VK: 0x2D, Extended: true},
		"home":        {VK: 0x24, Extended: true},
		"end":         {VK: 0x23, Extended: true},
		"pageup":      {VK: 0x21, Extended: true},
		"pgup":        {VK: 0x21, Extended: true},
		"pagedown":    {VK: 0x22, Extended: true},
		"pgdn":        {VK: 0x22, Extended: true},
		"left":        {VK: 0x25, Extended: true},
		"up":          {VK: 0x26, Extended: true},
		"right":       {VK: 0x27, Extended: true},
		"down":        {VK: 0x28, Extended: true},
		"capslock":    {VK: 0x14},
		"printscreen": {VK: 0x2C, Extended: true},
		"prtsc":       {VK: 0x2C, Extended: true},
		"apps":        {VK: 0x5D, Extended: true},
		"plus":        {VK: 0xBB},
		"equal":       {VK: 0xBB},
		"=":           {VK: 0xBB},
		"minus":       {VK: 0xBD},
		"-":           {VK: 0xBD},
		"comma":       {VK: 0xBC},
		",":           {VK: 0xBC},
		"period":      {VK: 0xBE},
		".":           {VK: 0xBE},
		"slash":       {VK: 0xBF},
		"/":           {VK: 0xBF},
		"backslash":   {VK: 0xDC},
		`\`:           {VK: 0xDC},
		"semicolon":   {VK: 0xBA},
		";":           {VK: 0xBA},
		"quote":       {VK: 0xDE},
		"'":           {VK: 0xDE},
		"backtick":    {VK: 0xC0},
		"`":           {VK: 0xC0},
		"[":           {VK: 0xDB},
		"]":           {VK: 0xDD},
		"f1":          {VK: 0x70},
		"f2":          {VK: 0x71},
		"f3":          {VK: 0x72},
		"f4":          {VK: 0x73},
		"f5":          {VK: 0x74},
		"f6":          {VK: 0x75},
		"f7":          {VK: 0x76},
		"f8":          {VK: 0x77},
		"f9":          {VK: 0x78},
		"f10":         {VK: 0x79},
		"f11":         {VK: 0x7A},
		"f12":         {VK: 0x7B},
		"volup":       {VK: 0xAF, Extended: true},
		"voldown":     {VK: 0xAE, Extended: true},
		"mute":        {VK: 0xAD, Extended: true},
	}
	k, ok := named[tok]
	return k, ok
}
