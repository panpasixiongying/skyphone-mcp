package android

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ScrcpyVersion      = "5.1"
	ScrcpyServerSHA256 = "7adb82c9634e015df3b34d7eef44a2a0fde4cd2a5d302a886e438e47f15c1739"
	ScrcpyServerURL    = "https://github.com/Genymobile/scrcpy/releases/download/v5.1/scrcpy-server-v5.1"
	DeviceServerPath   = "/data/local/tmp/scrcpy-server"

	typeInjectKeycode    byte = 0
	typeInjectText       byte = 1
	typeInjectTouchEvent byte = 2
	typeSetClipboard     byte = 9

	actionDown byte = 0
	actionUp   byte = 1
	actionMove byte = 2

	pointerGenericFinger int64 = -2
	keycodePaste         uint32 = 279
)

// EncodeTouch builds a scrcpy v5.1 32-byte TYPE_INJECT_TOUCH_EVENT packet.
func EncodeTouch(action byte, pointerID int64, x, y, screenW, screenH uint32) [32]byte {
	if screenW == 0 {
		screenW = 1
	} else if screenW > 0xFFFF {
		screenW = 0xFFFF
	}
	if screenH == 0 {
		screenH = 1
	} else if screenH > 0xFFFF {
		screenH = 0xFFFF
	}
	if x >= screenW {
		x = screenW - 1
	}
	if y >= screenH {
		y = screenH - 1
	}
	var pressure uint16 = 0xFFFF
	if action == actionUp {
		pressure = 0
	}
	var pkt [32]byte
	pkt[0] = typeInjectTouchEvent
	pkt[1] = action
	binary.BigEndian.PutUint64(pkt[2:10], uint64(pointerID))
	binary.BigEndian.PutUint32(pkt[10:14], x)
	binary.BigEndian.PutUint32(pkt[14:18], y)
	binary.BigEndian.PutUint16(pkt[18:20], uint16(screenW))
	binary.BigEndian.PutUint16(pkt[20:22], uint16(screenH))
	binary.BigEndian.PutUint16(pkt[22:24], pressure)
	return pkt
}

// EncodeKey builds a scrcpy v5.1 14-byte TYPE_INJECT_KEYCODE packet.
func EncodeKey(action byte, keycode uint32) [14]byte {
	var pkt [14]byte
	pkt[0] = typeInjectKeycode
	pkt[1] = action
	binary.BigEndian.PutUint32(pkt[2:6], keycode)
	return pkt
}

// EncodeText builds a scrcpy v5.1 TYPE_INJECT_TEXT packet (ASCII-safe fast path).
func EncodeText(text string) []byte {
	b := []byte(text)
	pkt := make([]byte, 5+len(b))
	pkt[0] = typeInjectText
	binary.BigEndian.PutUint32(pkt[1:5], uint32(len(b)))
	copy(pkt[5:], b)
	return pkt
}

// EncodeSetClipboard builds a scrcpy v5.1 TYPE_SET_CLIPBOARD packet (supports full UTF-8/Chinese).
func EncodeSetClipboard(seq int64, text string, paste bool) []byte {
	b := []byte(text)
	pkt := make([]byte, 14+len(b))
	pkt[0] = typeSetClipboard
	binary.BigEndian.PutUint64(pkt[1:9], uint64(seq))
	if paste {
		pkt[9] = 1
	}
	binary.BigEndian.PutUint32(pkt[10:14], uint32(len(b)))
	copy(pkt[14:], b)
	return pkt
}

// CachedServerPath returns the verified scrcpy-server cache path (~/.skyphone/bin/scrcpy-server-v5.1).
func CachedServerPath() string {
	if custom := strings.TrimSpace(os.Getenv("SKYPHONE_SCRCPY_SERVER")); custom != "" {
		return custom
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".skyphone", "bin", "scrcpy-server-v5.1")
}

// VerifyServerSHA256 checks that path matches the official scrcpy-server v5.1 digest.
func VerifyServerSHA256(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	actual := hex.EncodeToString(sum[:])
	if actual != ScrcpyServerSHA256 {
		return fmt.Errorf("scrcpy-server SHA-256 mismatch: expected %s, got %s", ScrcpyServerSHA256, actual)
	}
	return nil
}

// PrefetchServer downloads official scrcpy-server v5.1 and verifies its SHA-256 checksum.
func PrefetchServer(ctx context.Context) (string, error) {
	dest := CachedServerPath()
	if dest == "" {
		return "", fmt.Errorf("could not resolve cache directory")
	}
	if err := VerifyServerSHA256(dest); err == nil {
		return dest, nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ScrcpyServerURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 90 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download scrcpy-server failed: HTTP %d", resp.StatusCode)
	}
	tmp := fmt.Sprintf("%s.part-%d", dest, os.Getpid())
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(f, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := VerifyServerSHA256(tmp); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dest, nil
}

type scrcpyConn struct {
	serial   string
	scid     uint32
	port     int
	server   *exec.Cmd
	video    net.Conn
	ctrl     net.Conn
	screenW  uint32
	screenH  uint32
	lastUsed time.Time
	seq      int64
	mu       sync.Mutex
}

// ScrcpyPool keeps per-device scrcpy control sockets warm with idle TTL auto-cleanup.
// Falls back cleanly to adb shell input when scrcpy-server v5.1 is not cached.
type ScrcpyPool struct {
	adb     *Adb
	idleTTL time.Duration

	mu     sync.Mutex
	conns  map[string]*scrcpyConn
	stopCh chan struct{}
	once   sync.Once
}

// NewScrcpyPool creates a persistent scrcpy control pool.
func NewScrcpyPool(adb *Adb, idleTTL time.Duration) *ScrcpyPool {
	if idleTTL <= 0 {
		idleTTL = 5 * time.Minute
	}
	p := &ScrcpyPool{
		adb:     adb,
		idleTTL: idleTTL,
		conns:   make(map[string]*scrcpyConn),
		stopCh:  make(chan struct{}),
	}
	go p.reaper()
	return p
}

func (p *ScrcpyPool) reaper() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-p.stopCh:
			return
		case <-t.C:
			p.mu.Lock()
			var stale []*scrcpyConn
			now := time.Now()
			for k, c := range p.conns {
				if now.Sub(c.lastUsed) > p.idleTTL {
					stale = append(stale, c)
					delete(p.conns, k)
				}
			}
			p.mu.Unlock()
			for _, c := range stale {
				p.closeConn(c)
			}
		}
	}
}

// Close tears down all warm scrcpy sessions and forwards cleanly.
func (p *ScrcpyPool) Close() {
	p.once.Do(func() { close(p.stopCh) })
	p.mu.Lock()
	var all []*scrcpyConn
	for k, c := range p.conns {
		all = append(all, c)
		delete(p.conns, k)
	}
	p.mu.Unlock()
	for _, c := range all {
		p.closeConn(c)
	}
}

func (p *ScrcpyPool) closeConn(c *scrcpyConn) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctrl != nil {
		_ = c.ctrl.Close()
		c.ctrl = nil
	}
	if c.video != nil {
		_ = c.video.Close()
		c.video = nil
	}
	if c.server != nil && c.server.Process != nil {
		_ = c.server.Process.Kill()
		_, _ = c.server.Process.Wait()
		c.server = nil
	}
	if p.adb != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = p.adb.Output(ctx, "-s", c.serial, "forward", "--remove", fmt.Sprintf("tcp:%d", c.port))
		token := fmt.Sprintf("scid=%08x", c.scid)
		_, _ = p.adb.Shell(ctx, c.serial, "for p in $(pidof app_process app_process32 app_process64 2>/dev/null); do grep -a -q '"+token+"' /proc/$p/cmdline 2>/dev/null && kill $p 2>/dev/null; done; true")
	}
}

func (p *ScrcpyPool) getOrStart(ctx context.Context, serial string) (*scrcpyConn, error) {
	if err := p.adb.require(); err != nil {
		return nil, err
	}
	serverPath := CachedServerPath()
	if serverPath == "" || VerifyServerSHA256(serverPath) != nil {
		return nil, fmt.Errorf("scrcpy-server-v%s not cached/verified", ScrcpyVersion)
	}
	p.mu.Lock()
	if c, ok := p.conns[serial]; ok {
		c.lastUsed = time.Now()
		p.mu.Unlock()
		return c, nil
	}
	p.mu.Unlock()

	c, err := p.startConn(ctx, serial, serverPath)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	if existing, ok := p.conns[serial]; ok {
		p.mu.Unlock()
		p.closeConn(c)
		return existing, nil
	}
	p.conns[serial] = c
	p.mu.Unlock()
	return c, nil
}

func (p *ScrcpyPool) invalidate(serial string, c *scrcpyConn) {
	p.mu.Lock()
	if p.conns[serial] == c {
		delete(p.conns, serial)
	}
	p.mu.Unlock()
	p.closeConn(c)
}

func (p *ScrcpyPool) startConn(ctx context.Context, serial, serverPath string) (*scrcpyConn, error) {
	sz, err := p.adb.ScreenSize(ctx, serial)
	if err != nil {
		return nil, err
	}
	if _, err := p.adb.Output(ctx, "-s", serial, "push", serverPath, DeviceServerPath); err != nil {
		return nil, err
	}
	var rb [4]byte
	_, _ = rand.Read(rb[:])
	scid := binary.BigEndian.Uint32(rb[:]) & 0x7FFFFFFF
	if scid == 0 {
		scid = 0x1020304
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	sockName := fmt.Sprintf("localabstract:scrcpy_%08x", scid)
	if _, err := p.adb.Output(ctx, "-s", serial, "forward", fmt.Sprintf("tcp:%d", port), sockName); err != nil {
		return nil, err
	}
	remoteCmd := fmt.Sprintf(
		"CLASSPATH=%s app_process / com.genymobile.scrcpy.Server %s tunnel_forward=true audio=false control=true video_codec=h264 max_size=1056 max_fps=10 video_bit_rate=1000000 send_device_meta=true send_frame_meta=true send_dummy_byte=true clipboard_autosync=false cleanup=false log_level=warn scid=%08x",
		DeviceServerPath, ScrcpyVersion, scid,
	)
	server := exec.Command(p.adb.Path, "-s", serial, "shell", remoteCmd)
	hideWindow(server)
	server.Stdout = io.Discard
	server.Stderr = io.Discard
	if err := server.Start(); err != nil {
		_, _ = p.adb.Output(context.Background(), "-s", serial, "forward", "--remove", fmt.Sprintf("tcp:%d", port))
		return nil, err
	}

	addr := "127.0.0.1:" + strconv.Itoa(port)
	var videoConn, ctrlConn net.Conn
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		vc, err := net.DialTimeout("tcp", addr, 400*time.Millisecond)
		if err == nil {
			vc.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			var dummy [1]byte
			if _, rErr := io.ReadFull(vc, dummy[:]); rErr == nil && dummy[0] == 0 {
				var meta [68]byte
				if _, mErr := io.ReadFull(vc, meta[:]); mErr == nil {
					vc.SetReadDeadline(time.Time{})
					cc, cErr := net.DialTimeout("tcp", addr, 800*time.Millisecond)
					if cErr == nil {
						videoConn = vc
						ctrlConn = cc
						break
					}
				}
			}
			_ = vc.Close()
		}
		time.Sleep(80 * time.Millisecond)
	}
	c := &scrcpyConn{
		serial:   serial,
		scid:     scid,
		port:     port,
		server:   server,
		video:    videoConn,
		ctrl:     ctrlConn,
		screenW:  uint32(sz[0]),
		screenH:  uint32(sz[1]),
		lastUsed: time.Now(),
	}
	if videoConn == nil || ctrlConn == nil {
		p.closeConn(c)
		return nil, fmt.Errorf("timed out connecting to scrcpy-server on %s", serial)
	}
	// Drain video socket so scrcpy-server never blocks on backpressure.
	go func() {
		_, _ = io.Copy(io.Discard, videoConn)
	}()
	return c, nil
}

// Tap clicks (x, y) in physical pixels; uses warm scrcpy when available, else adb input tap.
func (p *ScrcpyPool) Tap(ctx context.Context, serial string, x, y int) (string, error) {
	if c, err := p.getOrStart(ctx, serial); err == nil {
		c.mu.Lock()
		c.lastUsed = time.Now()
		down := EncodeTouch(actionDown, pointerGenericFinger, uint32(x), uint32(y), c.screenW, c.screenH)
		up := EncodeTouch(actionUp, pointerGenericFinger, uint32(x), uint32(y), c.screenW, c.screenH)
		_, wErr := c.ctrl.Write(down[:])
		if wErr == nil {
			time.Sleep(35 * time.Millisecond)
			_, wErr = c.ctrl.Write(up[:])
		}
		c.mu.Unlock()
		if wErr == nil {
			return "scrcpy", nil
		}
		p.invalidate(serial, c)
	}
	_, err := p.adb.Shell(ctx, serial, fmt.Sprintf("input tap %d %d", x, y))
	return "adb", err
}

// Swipe drags from (x0,y0) to (x1,y1); uses warm scrcpy when available, else adb input swipe.
func (p *ScrcpyPool) Swipe(ctx context.Context, serial string, x0, y0, x1, y1, durMs int) (string, error) {
	if durMs < 60 {
		durMs = 240
	}
	if durMs > 3000 {
		durMs = 3000
	}
	if c, err := p.getOrStart(ctx, serial); err == nil {
		steps := durMs / 16
		if steps < 4 {
			steps = 4
		}
		c.mu.Lock()
		c.lastUsed = time.Now()
		down := EncodeTouch(actionDown, pointerGenericFinger, uint32(x0), uint32(y0), c.screenW, c.screenH)
		_, wErr := c.ctrl.Write(down[:])
		for i := 1; wErr == nil && i <= steps; i++ {
			t := float64(i) / float64(steps)
			cx := uint32(x0 + int(float64(x1-x0)*t))
			cy := uint32(y0 + int(float64(y1-y0)*t))
			mv := EncodeTouch(actionMove, pointerGenericFinger, cx, cy, c.screenW, c.screenH)
			_, wErr = c.ctrl.Write(mv[:])
			time.Sleep(time.Duration(durMs/steps) * time.Millisecond)
		}
		if wErr == nil {
			up := EncodeTouch(actionUp, pointerGenericFinger, uint32(x1), uint32(y1), c.screenW, c.screenH)
			_, wErr = c.ctrl.Write(up[:])
		}
		c.mu.Unlock()
		if wErr == nil {
			return "scrcpy", nil
		}
		p.invalidate(serial, c)
	}
	_, err := p.adb.Shell(ctx, serial, fmt.Sprintf("input swipe %d %d %d %d %d", x0, y0, x1, y1, durMs))
	return "adb", err
}

// PressKey sends a keycode using warm scrcpy when available, else adb input keyevent.
func (p *ScrcpyPool) PressKey(ctx context.Context, serial, keyName string) (string, error) {
	kc, ok := MapAndroidKeycode(keyName)
	if !ok {
		return "", fmt.Errorf("unknown Android key %q", keyName)
	}
	if c, err := p.getOrStart(ctx, serial); err == nil {
		c.mu.Lock()
		c.lastUsed = time.Now()
		down := EncodeKey(actionDown, kc)
		up := EncodeKey(actionUp, kc)
		_, wErr := c.ctrl.Write(down[:])
		if wErr == nil {
			_, wErr = c.ctrl.Write(up[:])
		}
		c.mu.Unlock()
		if wErr == nil {
			return "scrcpy", nil
		}
		p.invalidate(serial, c)
	}
	_, err := p.adb.Shell(ctx, serial, fmt.Sprintf("input keyevent %d", kc))
	return "adb", err
}

// TypeText sends ASCII or full UTF-8/Chinese text via scrcpy clipboard paste (with fallback to adb input text for ASCII).
func (p *ScrcpyPool) TypeText(ctx context.Context, serial, text string) (string, error) {
	if text == "" {
		return "noop", nil
	}
	isASCII := true
	for i := 0; i < len(text); i++ {
		if text[i] >= 0x80 {
			isASCII = false
			break
		}
	}
	if c, err := p.getOrStart(ctx, serial); err == nil {
		c.mu.Lock()
		c.lastUsed = time.Now()
		var wErr error
		if isASCII && len(text) <= 250 {
			_, wErr = c.ctrl.Write(EncodeText(text))
		} else {
			c.seq++
			pkt := EncodeSetClipboard(c.seq, text, true)
			_, wErr = c.ctrl.Write(pkt)
		}
		c.mu.Unlock()
		if wErr == nil {
			return "scrcpy", nil
		}
		p.invalidate(serial, c)
	}
	if !isASCII {
		return "", fmt.Errorf("non-ASCII/Chinese text on Android requires cached scrcpy-server v%s (run `skyphone-mcp prefetch-scrcpy`)", ScrcpyVersion)
	}
	// Safely escape single-quoted ASCII string for adb input text.
	escaped := strings.ReplaceAll(text, " ", "%s")
	escaped = strings.ReplaceAll(escaped, "'", `'\''`)
	_, err := p.adb.Shell(ctx, serial, "input text '"+escaped+"'")
	return "adb", err
}
