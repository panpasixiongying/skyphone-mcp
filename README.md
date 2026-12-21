<div align="center">

**简体中文** · [English](docs/README_en.md)

<img src="plugin/assets/logo.svg" alt="skyphone-mcp logo" width="84" />

# skyphone-mcp

**零订阅、单文件、毫秒级响应的 Windows 桌面 + Android 双栖 MCP 插件。**

去掉 Skydive 私有协议与 ChatGPT 账号依赖，直接让你正在用的 AI Agent（Antigravity / Claude Code / Codex / Cursor / Gemini CLI 等）接管电脑和手机。

[![Release](https://img.shields.io/badge/Release-v0.2.0-2563eb)](https://github.com/panpasixiongying/skyphone-mcp/releases/tag/v0.2.0) [![License](https://img.shields.io/badge/License-MIT-34d399)](LICENSE) [![Go](https://img.shields.io/badge/Go-1.27+_CGO__ENABLED%3D0-0284c7)](go.mod)

</div>

---

## 一、真机实测：工具到底有多快？

以下耗时是在 **Windows 10（1920×1080）** 上，通过常驻 `skyphone-mcp.exe serve` 的真实 `stdio` JSON-RPC 往返实测结果（非理论估算）：

| MCP 工具 | 实测耗时 | 响应大小 | 实现原理 |
| :--- | ---: | ---: | :--- |
| `clipboard_get` | **0.1 ms** | 126 B | Win32 原生内存直读 |
| `list_windows` | **3.3 ms** | 7.8 KB | 原生 `EnumWindows` + DWM 实际边界（过滤隐形幽灵窗口） |
| `ui_tree`（冷启动） | **139.3 ms** | 3.7 KB | 首次拉起常驻 `skyphone-uia.exe` |
| `ui_tree`（**热态**） | **6.4 ms** | 3.7 KB | 复用常驻 .NET UI Automation 进程，免冷启动 |
| `screenshot`（单窗口 JPEG） | **23.0 ms** | 23.6 KB | 零拷贝 `CreateDIBSection` + `GdiFlush` + `PrintWindow`（支持被遮挡后台窗口） |
| `screenshot`（1920×1080 全屏 JPEG） | **56.9 ms** | 57.7 KB | 含缩放至 960×540 与 JPEG 编码 |

> **快了多少？**  
> 传统的“每步重新拉起 PowerShell 脚本 / `adb screencap`”方案，单步通常在 **300–1500 ms** 量级；对比本机实测的 **0.1–23 ms**（窗口级操作/读取），核心工具层快了 **十倍到几十倍**。  
> 而实际决定整体体感的还有云端模型每思考一轮的 **1.5–4 秒**，所以 `skyphone-mcp` 通过 **`ui_tree` + `click_element`**（能读控件树就不反复截图）和 **`act_and_observe`**（动作 + 等稳定 + 回图合并成 1 轮），直接砍掉一半左右的模型往返轮数。

---

## 二、实战例子：让 Agent “打开记事本写『你真厉害』并截图”

在 Antigravity 里直接说一句话：*“打开记事本写一句话 你真厉害 并截图给你看”*。整个过程只用了 **3 个核心步骤**：

1. **`launch_app("notepad")`** → 通过 `ShellExecuteW` 无 shell 注入拉起 `notepad.exe`。
2. **`ui_tree(window="notepad")` → `click_element(hwnd=3020696, auto_id="15")`** → **6.4 ms**（热态）读出结构化控件树（编辑区 `Document`、`auto_id: "15"`、状态栏、菜单栏），精准聚焦编辑区，无需瞎猜坐标。
3. **`act_and_observe(action="type_text", params={"text": "你真厉害"}, hwnd=3020696, include_ui=true)`** → 写入中文、自动等待画面变化稳定，并在**同一回合**回传窗口截图和最新控件树（标题栏已变为 `*无标题 - 记事本`）。

<p align="center">
  <img src="docs/assets/notepad-demo.jpg" alt="skyphone-mcp 实测打开记事本并输入“你真厉害”的截图" width="760" />
</p>

### 顺便记录两个实测抓出并已修好的坑

1. **中文输入法开启时 `KEYEVENTF_UNICODE` 可能被吞字**：第一次实测记事本时 `SendInput` 返回成功但没落字；已在 `v0.2.0` 改为**遇到非 ASCII / 中文或换行时默认走剪贴板粘贴 + 自动恢复原剪贴板**（显式传 `"paste": false` 仍可强制走 Unicode 键入）。
2. **整图平均帧差对少量文字变化不敏感**：在空白记事本里打 4 个汉字，整图均值变化远小于 `1.2`。已升级为 **`128×72` 局部格子变化检测**（整图均值 ≥ 1.2 **或** ≥ 2 个格子亮度变化 ≥ 14 即判定 `screen_changed: true`）。
3. **远程桌面环境下 `GetDIBits` 返回 0**：已切换为零拷贝 `CreateDIBSection` + `GdiFlush`，在物理屏与被遮挡后台窗口（`PrintWindow`）上实测均稳定出图。

---

## 三、和 CDP / 传统脚本 / Skydive 怎么选？（说大实话）

| 对比维度 | `skyphone-mcp` | CDP（浏览器调试协议） | 传统脚本 / `adb screencap` | `skyphone`（Skydive 协议） |
| :--- | :--- | :--- | :--- | :--- |
| **控制范围** | **全 Windows 桌面 + 后台窗口 + 安卓手机** | 仅限浏览器网页 | 取决于脚本，维护重 | 安卓/模拟器/iOS 模拟器 |
| **单次操作耗时** | **0.1–23 ms**（窗口级实测） | **毫秒级**（内核直调 DOM/JS） | 300–1500 ms（冷启动开销大） | 触控 ~2 ms / 云端步间 ~0.93 s |
| **网页表单/复杂 DOM** | 靠 UIA 或坐标，一般 | **最强**（批处理 JS、不抢焦点） | 较弱 | 视觉驱动 |
| **抢不抢鼠标焦点** | `ui_tree`/`screenshot` 不抢；真实点击会动鼠标 | **不抢** | 通常会抢 | 仅手机端 |
| **额外账号/订阅** | **零（直接用你的 Agent）** | 零 | 零 | 需付费 ChatGPT 订阅（Plus 为限时活动） |
| **实时语音连续打断** | 不支持（走宿主 Agent 回合） | 不支持 | 不支持 | **支持**（WebRTC 双工） |

**一句话分工**：
- **网页 / Web 应用** → 用 **CDP / 浏览器工具**（不抢焦点、可批处理 JS）
- **桌面软件 / 系统弹窗 / 安卓手机 / 电脑↔手机剪贴板联动** → 用 **`skyphone-mcp`**（6–23 ms 级别、零额外订阅）

---

## 四、下载与安装

### 1. 直接下载打包好的 Release（Windows x64，3.54 MB，零依赖）

从 [Releases (`v0.2.0`)](https://github.com/panpasixiongying/skyphone-mcp/releases/tag/v0.2.0) 下载 `skyphone-mcp-windows-x64-v0.2.0.zip`（附 `.sha256` 校验文件），解压后在 PowerShell 运行：

```powershell
# 一键安装到 Antigravity + Claude Code + Cursor + Codex + Gemini CLI
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent all

# 或者只装给某一个 Agent
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent antigravity
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent codex
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent gemini
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent claude
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Agent cursor
```

安装完成后运行自检：

```powershell
& "$env:USERPROFILE\.skyphone-mcp\bin\skyphone-mcp.exe" doctor
```

（若只装了 Antigravity，路径为 `$env:USERPROFILE\.gemini\config\plugins\skyphone-mcp\bin\skyphone-mcp.exe`，并会在插件目录生成完整的 `plugin.json`、`mcp_config.json`、`skills/` 和 `rules/AGENTS.md`。）

### 2. 已安装过二进制时，手动注册其他 Agent

`install` 命令会自动把原配置备份为 `.bak`，且已存在时幂等跳过：

```powershell
# Codex（写入 %USERPROFILE%\.codex\config.toml）
skyphone-mcp.exe install --agent codex

# Gemini CLI（写入 %USERPROFILE%\.gemini\settings.json）
skyphone-mcp.exe install --agent gemini

# Claude Code / Cursor（默认写入当前目录 .\.mcp.json，也可用 --path 指定全局配置）
skyphone-mcp.exe install --agent claude
skyphone-mcp.exe install --agent cursor --path "$env:USERPROFILE\.cursor\mcp.json"
```

### 3. 从源码编译（Windows 10/11）

仅需 **Go 1.27+**（纯标准库，`CGO_ENABLED=0`，无需 C/C++ 工具链）与 Windows 自带的 **.NET Framework 4.x `csc.exe`**：

```powershell
powershell -ExecutionPolicy Bypass -File .\build.ps1 -Install -Package
```

产物为 `dist\skyphone-mcp.exe`（约 8.4 MB）、`dist\skyphone-uia.exe`（约 14 KB）和独立分发包 `dist\skyphone-mcp-windows-x64-v0.2.0.zip` + `.sha256`。

---

## 五、接入安卓手机（可选）

1. 安装 `adb`（例如 `winget install Google.PlatformTools`）或设置 `SKYPHONE_ADB`；程序也会自动探测 Android SDK / MuMu / 雷电 / 夜神常见路径。
2. 提前下载并校验 SHA-256 的 `scrcpy-server` v5.1（开启常驻控制连接池，触控更快且支持中文剪贴板粘贴；未缓存时自动回退到 `adb shell input`）：

```powershell
skyphone-mcp.exe prefetch-scrcpy
```

3. 运行 `skyphone-mcp.exe doctor` 确认 `android_devs` 和 `scrcpy_cached: true`。

---

## 六、远程 HTTP 模式（给 Gemini 手机 App 等客户端）

消费级 Gemini 手机 App 不支持本地 `stdio`，只支持公网 HTTPS 的 Streamable HTTP MCP。需要远程调用时，可让 `skyphone-mcp` 监听本机回环并配合 HTTPS 隧道（如 Cloudflare Tunnel / Tailscale Funnel）：

```powershell
skyphone-mcp.exe serve --transport http --bind 127.0.0.1:8788 --token "<至少16位随机密钥>"
```

- 绑定非回环地址时**强制要求** `--token`（或 `SKYPHONE_MCP_TOKEN`）≥ 16 位，采用常量时间校验。
- 默认检查 `Origin` 防御本机 DNS rebinding。
- 只需查看画面/控件树时，建议加上 `--read-only`。

---

## 七、内置 16 个 MCP 工具

| 分类 | 工具 | 说明 |
| :--- | :--- | :--- |
| **发现与窗口** | `list_targets` | 列出本机桌面（显示器/光标/前台窗口/UIA 状态）与在线安卓设备 |
| | `list_windows` | 枚举可见窗口（`hwnd`、标题、进程、边界、焦点状态） |
| | `window_action` | `focus` / `minimize` / `maximize` / `restore` / `close` / `move_resize` |
| **观察** | `screenshot` | 全屏 / 指定显示器 / **指定后台窗口**截图，返回图像与精确坐标缩放比例 |
| | `ui_tree` | Windows UI Automation 控件树 / Android `uiautomator` 节点 |
| **操作** | `click` | 物理坐标单击 / 双击 / 右键 / 中键 |
| | `click_element` | 按文本/`auto_id`/`control_type` 优先走 UIA 原生触发，失败回退鼠标点击 |
| | `drag` | 桌面拖拽 / 安卓滑动 |
| | `scroll` | 桌面滚轮 / 安卓滚动滑动 |
| | `type_text` | UTF-8 文本输入（中文/换行默认剪贴板粘贴+自动恢复；支持 `paste` 参数） |
| | `hotkey` | 组合键（如 `ctrl+c`、`alt+tab`、`win+r`、`enter`、`f5`） |
| | `nav` | 安卓系统导航（`back`/`home`/`recents`/`notifications`/`wake`/`sleep`）及桌面等效快捷键 |
| | `launch_app` | 中英文别名或路径启动（记事本/计算器/设置/微信/支付宝/相机等） |
| **联动与闭环** | `clipboard_get` / `clipboard_set` | 读写系统剪贴板，便于电脑与手机传内容 |
| | `act_and_observe` | 动作 + `128×72` 帧差等待稳定 + 回传截图（可选附带 UI 树） |

---

## 八、环境变量与安全护栏

| 变量 | 作用 |
| :--- | :--- |
| `SKYPHONE_ADB` | 指定 `adb` 可执行文件路径 |
| `SKYPHONE_SCRCPY_SERVER` | 指定 `scrcpy-server-v5.1` 路径 |
| `SKYPHONE_UIA_HELPER` | 指定 `skyphone-uia.exe` 路径 |
| `SKYPHONE_READ_ONLY` | 设为 `true` / `1` 禁用所有写操作 |
| `SKYPHONE_DENY_APPS` | 禁止文本输入的敏感进程/窗口关键词（默认拦截常见密码管理器；设为 `none` 关闭） |
| `SKYPHONE_MCP_TOKEN` | HTTP 模式 Bearer 鉴权密钥 |

**安全说明**：本插件**不暴露任何任意 shell / 命令执行工具**，更多细节见 [SECURITY.md](SECURITY.md)。

---

## 致谢与协议

- `scrcpy-server` v5.1 协议常量、SHA-256 校验流程、安卓 App 中英文别名与 UIAutomator 匹配策略受 [qybaihe/skyphone](https://github.com/qybaihe/skyphone)（`MIT OR Apache-2.0`）启发。
- 本项目采用 [MIT License](LICENSE) 开源。
