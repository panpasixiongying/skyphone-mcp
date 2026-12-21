package desktop

import (
	"image"
	"image/color"
	"testing"
	"unsafe"
)

func TestInputStructSizesAMD64(t *testing.T) {
	if unsafe.Sizeof(mouseInput{}) != 40 {
		t.Fatalf("mouseInput size = %d, want 40", unsafe.Sizeof(mouseInput{}))
	}
	if unsafe.Sizeof(keybdInput{}) != 40 {
		t.Fatalf("keybdInput size = %d, want 40", unsafe.Sizeof(keybdInput{}))
	}
}

func TestMapVirtualDesktop(t *testing.T) {
	x, y := MapVirtualDesktop(0, 0, 0, 0, 1920, 1080)
	if x != 0 || y != 0 {
		t.Fatalf("origin = (%d,%d), want (0,0)", x, y)
	}
	x, y = MapVirtualDesktop(1919, 1079, 0, 0, 1920, 1080)
	if x != 65535 || y != 65535 {
		t.Fatalf("max = (%d,%d), want (65535,65535)", x, y)
	}
	// Multi-monitor with negative left origin.
	x, y = MapVirtualDesktop(-1920, 0, -1920, 0, 3840, 1080)
	if x != 0 || y != 0 {
		t.Fatalf("neg origin = (%d,%d), want (0,0)", x, y)
	}
}

func TestParseHotkey(t *testing.T) {
	mods, k, err := ParseHotkey("ctrl+shift+s")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(mods) != 2 || mods[0].VK != 0x11 || mods[1].VK != 0x10 || k.VK != 'S' {
		t.Fatalf("unexpected parse: mods=%+v key=%+v", mods, k)
	}
	mods, k, err = ParseHotkey("win+r")
	if err != nil || len(mods) != 1 || mods[0].VK != 0x5B || !mods[0].Extended || k.VK != 'R' {
		t.Fatalf("unexpected win+r: mods=%+v key=%+v err=%v", mods, k, err)
	}
	if _, _, err := ParseHotkey("bogus+a"); err == nil {
		t.Fatal("expected error for unknown modifier")
	}
}

func TestFrameDiffAndEncodeCapture(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 200, 100))
	b := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			a.SetRGBA(x, y, color.RGBA{R: 10, G: 10, B: 10, A: 255})
			b.SetRGBA(x, y, color.RGBA{R: 200, G: 200, B: 200, A: 255})
		}
	}
	fa := GrayFingerprint(a)
	fb := GrayFingerprint(b)
	if d := FrameMAD(fa, fa); d != 0 {
		t.Fatalf("identical diff = %f, want 0", d)
	}
	if d := FrameMAD(fa, fb); d < 100 {
		t.Fatalf("expected large diff, got %f", d)
	}
	if !FrameChanged(fa, fb) {
		t.Fatal("expected FrameChanged=true for large diff")
	}
	// Tiny localized change (e.g. a few typed characters) should trigger FrameChanged too.
	c := image.NewRGBA(image.Rect(0, 0, 200, 100))
	copy(c.Pix, a.Pix)
	for y := 4; y < 10; y++ {
		for x := 4; x < 16; x++ {
			c.SetRGBA(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
		}
	}
	if !FrameChanged(fa, GrayFingerprint(c)) {
		t.Fatal("expected FrameChanged=true for small localized edit")
	}
	capRes, err := EncodeCapture(a, Rect{0, 0, 400, 200}, 100, "jpeg", 80)
	if err != nil {
		t.Fatalf("EncodeCapture failed: %v", err)
	}
	if capRes.Width != 100 || capRes.Height != 50 || len(capRes.Data) == 0 {
		t.Fatalf("unexpected capture: %+v bytes=%d", capRes, len(capRes.Data))
	}
	if capRes.ScaleX != 4 || capRes.ScaleY != 4 {
		t.Fatalf("unexpected scale: (%f,%f)", capRes.ScaleX, capRes.ScaleY)
	}
}
