package android

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DeviceInfo describes a connected Android device or emulator.
type DeviceInfo struct {
	Serial   string `json:"serial"`
	State    string `json:"state"`
	Brand    string `json:"brand,omitempty"`
	Model    string `json:"model,omitempty"`
	Version  string `json:"android_version,omitempty"`
	Physical [2]int `json:"physical_size,omitempty"`
}

// UIElement describes a visible node from Android uiautomator XML.
type UIElement struct {
	Text        string `json:"text,omitempty"`
	ContentDesc string `json:"content_desc,omitempty"`
	ResourceID  string `json:"resource_id,omitempty"`
	Class       string `json:"class,omitempty"`
	Clickable   bool   `json:"clickable"`
	Enabled     bool   `json:"enabled"`
	Bounds      [4]int `json:"bounds"`
	CX          int    `json:"cx"`
	CY          int    `json:"cy"`
}

func (e UIElement) Label() string {
	if e.Text != "" {
		return e.Text
	}
	if e.ContentDesc != "" {
		return e.ContentDesc
	}
	return e.ResourceID
}

// Adb wraps the Android Debug Bridge CLI.
type Adb struct {
	Path string
}

// DiscoverAdb locates adb via SKYPHONE_ADB, PATH, Android SDK, or common emulator paths.
func DiscoverAdb() *Adb {
	if env := strings.TrimSpace(os.Getenv("SKYPHONE_ADB")); env != "" {
		if _, err := os.Stat(env); err == nil {
			return &Adb{Path: env}
		}
	}
	if p, err := exec.LookPath("adb"); err == nil {
		return &Adb{Path: p}
	}
	var candidates []string
	if runtime.GOOS == "windows" {
		localApp := os.Getenv("LOCALAPPDATA")
		candidates = []string{
			filepath.Join(localApp, "Android", "Sdk", "platform-tools", "adb.exe"),
			`C:\platform-tools\adb.exe`,
			`C:\Program Files\Netease\MuMu Player 12\shell\adb.exe`,
			`C:\Program Files\Netease\MuMuPlayer-12.0\shell\adb.exe`,
			`D:\Program Files\Netease\MuMu Player 12\shell\adb.exe`,
			`C:\LDPlayer\LDPlayer9\adb.exe`,
			`C:\Program Files (x86)\Nox\bin\nox_adb.exe`,
		}
	} else {
		home, _ := os.UserHomeDir()
		candidates = []string{
			filepath.Join(home, "Library", "Android", "sdk", "platform-tools", "adb"),
			filepath.Join(home, "Android", "Sdk", "platform-tools", "adb"),
			"/opt/homebrew/bin/adb",
			"/usr/local/bin/adb",
		}
	}
	for _, c := range candidates {
		if c != "" {
			if _, err := os.Stat(c); err == nil {
				return &Adb{Path: c}
			}
		}
	}
	return nil
}

func hideWindow(cmd *exec.Cmd) {
	if runtime.GOOS == "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	}
}

func (a *Adb) require() error {
	if a == nil || a.Path == "" {
		return fmt.Errorf("adb not found; install Android Platform Tools (Windows: `winget install Google.PlatformTools`) or set SKYPHONE_ADB")
	}
	return nil
}

// Output runs adb with args and returns stdout bytes.
func (a *Adb) Output(ctx context.Context, args ...string) ([]byte, error) {
	if err := a.require(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, a.Path, args...)
	hideWindow(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return nil, fmt.Errorf("adb %s: %w (%s)", strings.Join(args, " "), err, msg)
		}
		return nil, fmt.Errorf("adb %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

// Shell runs `adb -s <serial> shell <script>` and returns trimmed stdout.
func (a *Adb) Shell(ctx context.Context, serial, script string) (string, error) {
	out, err := a.Output(ctx, "-s", serial, "shell", script)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

var wmSizeRe = regexp.MustCompile(`(\d+)x(\d+)`)

// ListDevices returns all online Android devices with metadata.
func (a *Adb) ListDevices(ctx context.Context) ([]DeviceInfo, error) {
	if a == nil || a.Path == "" {
		return nil, nil
	}
	out, err := a.Output(ctx, "devices")
	if err != nil {
		return nil, err
	}
	var devs []DeviceInfo
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") {
			continue
		}
		cols := strings.Fields(line)
		if len(cols) < 2 {
			continue
		}
		info := DeviceInfo{Serial: cols[0], State: cols[1]}
		if info.State == "device" {
			info.Brand, _ = a.Shell(ctx, info.Serial, "getprop ro.product.brand")
			info.Model, _ = a.Shell(ctx, info.Serial, "getprop ro.product.model")
			info.Version, _ = a.Shell(ctx, info.Serial, "getprop ro.build.version.release")
			if sz, err := a.ScreenSize(ctx, info.Serial); err == nil {
				info.Physical = sz
			}
		}
		devs = append(devs, info)
	}
	return devs, nil
}

// ScreenSize returns physical/override screen resolution from `wm size`.
func (a *Adb) ScreenSize(ctx context.Context, serial string) ([2]int, error) {
	out, err := a.Shell(ctx, serial, "wm size")
	if err != nil {
		return [2]int{}, err
	}
	// Prefer "Override size" if present.
	var fallback [2]int
	for _, line := range strings.Split(out, "\n") {
		m := wmSizeRe.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		w, _ := strconv.Atoi(m[1])
		h, _ := strconv.Atoi(m[2])
		if strings.Contains(line, "Override") && w > 0 && h > 0 {
			return [2]int{w, h}, nil
		}
		if fallback[0] == 0 && w > 0 && h > 0 {
			fallback = [2]int{w, h}
		}
	}
	if fallback[0] == 0 {
		return [2]int{}, fmt.Errorf("could not parse wm size: %q", out)
	}
	return fallback, nil
}

// ScreenshotPNG captures the Android screen via `adb exec-out screencap -p`.
func (a *Adb) ScreenshotPNG(ctx context.Context, serial string) ([]byte, error) {
	return a.Output(ctx, "-s", serial, "exec-out", "screencap", "-p")
}

// DumpUI dumps and parses visible Android UIAutomator elements.
func (a *Adb) DumpUI(ctx context.Context, serial string, maxNodes int) ([]UIElement, error) {
	const remoteXML = "/data/local/tmp/skyphone-mcp-ui.xml"
	if _, err := a.Shell(ctx, serial, "uiautomator dump "+remoteXML+" >/dev/null 2>&1"); err != nil {
		return nil, err
	}
	raw, err := a.Output(ctx, "-s", serial, "shell", "cat "+remoteXML)
	if err != nil {
		return nil, err
	}
	sz, _ := a.ScreenSize(ctx, serial)
	els, err := ParseUIAutomatorXML(string(raw), sz[0], sz[1])
	if err != nil {
		return nil, err
	}
	if maxNodes > 0 && len(els) > maxNodes {
		els = els[:maxNodes]
	}
	return els, nil
}

var boundsRe = regexp.MustCompile(`^\[(-?\d+),(-?\d+)\]\[(-?\d+),(-?\d+)\]$`)

// ParseUIAutomatorXML parses Android uiautomator XML into compact visible elements.
func ParseUIAutomatorXML(rawXML string, screenW, screenH int) ([]UIElement, error) {
	dec := xml.NewDecoder(strings.NewReader(rawXML))
	var out []UIElement
	hiddenDepth := 0
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, fmt.Errorf("invalid UIAutomator XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Local != "node" {
				continue
			}
			attr := func(name string) string {
				for _, a := range t.Attr {
					if a.Name.Local == name {
						return a.Value
					}
				}
				return ""
			}
			if attr("visible-to-user") == "false" && hiddenDepth == 0 {
				hiddenDepth = depth
			}
			if hiddenDepth > 0 {
				continue
			}
			b, ok := parseAndroidBounds(attr("bounds"))
			if !ok {
				continue
			}
			if b[2] <= 0 || b[3] <= 0 {
				continue
			}
			if screenW > 0 && b[0] >= screenW {
				continue
			}
			if screenH > 0 && b[1] >= screenH {
				continue
			}
			text := strings.TrimSpace(attr("text"))
			desc := strings.TrimSpace(attr("content-desc"))
			resID := strings.TrimSpace(attr("resource-id"))
			cls := attr("class")
			if idx := strings.LastIndex(cls, "."); idx >= 0 {
				cls = cls[idx+1:]
			}
			clickable := attr("clickable") == "true"
			enabled := attr("enabled") != "false"
			if !clickable && text == "" && desc == "" {
				continue
			}
			out = append(out, UIElement{
				Text:        text,
				ContentDesc: desc,
				ResourceID:  resID,
				Class:       cls,
				Clickable:   clickable,
				Enabled:     enabled,
				Bounds:      b,
				CX:          (b[0] + b[2]) / 2,
				CY:          (b[1] + b[3]) / 2,
			})
		case xml.EndElement:
			if hiddenDepth == depth {
				hiddenDepth = 0
			}
			depth--
		}
	}
	return out, nil
}

func parseAndroidBounds(raw string) ([4]int, bool) {
	m := boundsRe.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) != 5 {
		return [4]int{}, false
	}
	var b [4]int
	for i := 0; i < 4; i++ {
		v, err := strconv.Atoi(m[i+1])
		if err != nil {
			return [4]int{}, false
		}
		b[i] = v
	}
	if b[2] <= b[0] || b[3] <= b[1] {
		return [4]int{}, false
	}
	return b, true
}

// FindElement ranks visible enabled elements: exact > prefix > substring > resource-id, preferring clickable.
func FindElement(elements []UIElement, query string) *UIElement {
	ql := strings.ToLower(strings.TrimSpace(query))
	if ql == "" {
		return nil
	}
	bestIdx := -1
	bestScore := 1 << 30
	for i := range elements {
		e := &elements[i]
		if !e.Enabled {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(e.Text))
		d := strings.ToLower(strings.TrimSpace(e.ContentDesc))
		dTrim := strings.Trim(d, `"“”`)
		r := strings.ToLower(e.ResourceID)
		rank := -1
		switch {
		case (t != "" && t == ql) || (d != "" && d == ql):
			rank = 0
		case (dTrim != "" && strings.HasPrefix(dTrim, ql)) || (t != "" && strings.HasPrefix(t, ql)):
			rank = 10
		case (t != "" && strings.Contains(t, ql)) || (d != "" && strings.Contains(d, ql)):
			rank = 20
		case r != "" && strings.Contains(r, ql):
			rank = 30
		default:
			continue
		}
		if !e.Clickable {
			rank += 100
		}
		if rank < bestScore {
			bestScore = rank
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return nil
	}
	return &elements[bestIdx]
}

var androidAppAliases = map[string]string{
	"微信":      "com.tencent.mm",
	"wechat":  "com.tencent.mm",
	"weixin":  "com.tencent.mm",
	"支付宝":     "com.eg.android.AlipayGphone",
	"alipay":  "com.eg.android.AlipayGphone",
	"qq":      "com.tencent.mobileqq",
	"抖音":      "com.ss.android.ugc.aweme",
	"douyin":  "com.ss.android.ugc.aweme",
	"tiktok":  "com.ss.android.ugc.aweme",
	"淘宝":      "com.taobao.taobao",
	"taobao":  "com.taobao.taobao",
	"京东":      "com.jingdong.app.mall",
	"jd":      "com.jingdong.app.mall",
	"拼多多":     "com.xunmeng.pinduoduo",
	"美团":      "com.sankuai.meituan",
	"高德":      "com.autonavi.minimap",
	"高德地图":    "com.autonavi.minimap",
	"amap":    "com.autonavi.minimap",
	"b站":      "tv.danmaku.bili",
	"哔哩哔哩":    "tv.danmaku.bili",
	"bilibili": "tv.danmaku.bili",
	"小红书":     "com.xingin.xhs",
	"rednote": "com.xingin.xhs",
	"微博":      "com.sina.weibo",
	"设置":      "com.android.settings",
	"settings": "com.android.settings",
	"浏览器":     "com.android.chrome",
	"chrome":  "com.android.chrome",
	"计算器":     "com.android.calculator2",
	"calculator": "com.android.calculator2",
	"时钟":      "com.google.android.deskclock",
	"clock":   "com.google.android.deskclock",
	"日历":      "com.google.android.calendar",
	"calendar": "com.google.android.calendar",
}

func cameraPackage(brand string) string {
	switch strings.ToLower(strings.TrimSpace(brand)) {
	case "oppo", "oneplus", "realme":
		return "com.oplus.camera"
	case "xiaomi", "redmi", "poco", "vivo", "iqoo":
		return "com.android.camera"
	case "huawei", "honor":
		return "com.huawei.camera"
	case "samsung":
		return "com.sec.android.app.camera"
	default:
		return "com.google.android.GoogleCamera"
	}
}

var safePkgRe = regexp.MustCompile(`^[A-Za-z0-9._]+$`)

// LaunchApp launches an Android app by alias or package name.
func (a *Adb) LaunchApp(ctx context.Context, serial, query string) (string, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return "", fmt.Errorf("app name or package must not be empty")
	}
	lower := strings.ToLower(q)
	if lower == "camera" || lower == "相机" || lower == "拍照" {
		brand, _ := a.Shell(ctx, serial, "getprop ro.product.brand")
		pkg := cameraPackage(brand)
		_, err := a.Shell(ctx, serial, "am start -a android.media.action.STILL_IMAGE_CAMERA >/dev/null 2>&1 || monkey -p "+pkg+" -c android.intent.category.LAUNCHER 1 2>&1")
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Launched camera (%s) on %s", pkg, serial), nil
	}
	pkg := q
	if mapped, ok := androidAppAliases[lower]; ok {
		pkg = mapped
	}
	if !safePkgRe.MatchString(pkg) {
		return "", fmt.Errorf("invalid Android package name or unknown alias %q", q)
	}
	out, err := a.Shell(ctx, serial, "monkey -p "+pkg+" -c android.intent.category.LAUNCHER 1 2>&1")
	if err != nil {
		return "", err
	}
	if strings.Contains(out, "No activities found") || strings.Contains(out, "monkey aborted") {
		return "", fmt.Errorf("could not launch %q: %s", q, out)
	}
	return fmt.Sprintf("Launched %s on %s", pkg, serial), nil
}

// Nav executes system navigation keyevents/commands.
func (a *Adb) Nav(ctx context.Context, serial, action string) error {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "back":
		_, err := a.Shell(ctx, serial, "input keyevent 4")
		return err
	case "home":
		_, err := a.Shell(ctx, serial, "input keyevent 3")
		return err
	case "recents":
		_, err := a.Shell(ctx, serial, "input keyevent 187")
		return err
	case "notifications":
		_, err := a.Shell(ctx, serial, "cmd statusbar expand-notifications")
		return err
	case "wake":
		_, err := a.Shell(ctx, serial, "input keyevent 224")
		return err
	case "sleep":
		_, err := a.Shell(ctx, serial, "input keyevent 223")
		return err
	default:
		return fmt.Errorf("unknown nav action %q (expected back, home, recents, notifications, wake, sleep)", action)
	}
}

// MapAndroidKeycode maps friendly key names to Android KeyEvent codes.
func MapAndroidKeycode(name string) (uint32, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "enter", "return":
		return 66, true
	case "back", "esc", "escape":
		return 4, true
	case "home":
		return 3, true
	case "recents", "apps":
		return 187, true
	case "backspace", "del", "delete":
		return 67, true
	case "tab":
		return 61, true
	case "space":
		return 62, true
	case "up":
		return 19, true
	case "down":
		return 20, true
	case "left":
		return 21, true
	case "right":
		return 22, true
	case "volup":
		return 24, true
	case "voldown":
		return 25, true
	case "power":
		return 26, true
	case "wake":
		return 224, true
	case "sleep":
		return 223, true
	case "paste":
		return 279, true
	default:
		return 0, false
	}
}

// ForegroundPackage best-effort returns the active Android app package name.
func (a *Adb) ForegroundPackage(ctx context.Context, serial string) string {
	ctx2, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	out, err := a.Shell(ctx2, serial, "dumpsys activity activities | grep -m1 mResumedActivity")
	if err != nil {
		return ""
	}
	return out
}
