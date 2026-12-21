package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"skyphone-mcp/internal/android"
	"skyphone-mcp/internal/desktop"
	"skyphone-mcp/internal/mcp"
	"skyphone-mcp/internal/safety"
)

func main() {
	desktop.InitDPI()

	args := os.Args[1:]
	if len(args) == 0 {
		if err := runServe(nil); err != nil {
			fatalf("%v", err)
		}
		return
	}
	switch args[0] {
	case "serve":
		if err := runServe(args[1:]); err != nil {
			fatalf("%v", err)
		}
	case "doctor":
		if err := runDoctor(); err != nil {
			fatalf("%v", err)
		}
	case "install":
		if err := runInstall(args[1:]); err != nil {
			fatalf("%v", err)
		}
	case "prefetch-scrcpy":
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		p, err := android.PrefetchServer(ctx)
		if err != nil {
			fatalf("%v", err)
		}
		fmt.Printf("Verified scrcpy-server v%s at %s\n", android.ScrcpyVersion, p)
	case "version", "--version", "-v":
		fmt.Printf("%s %s\n", mcp.ServerName, mcp.ServerVersion)
	case "help", "--help", "-h":
		printUsage()
	default:
		// Allow flags directly on default command (e.g. skyphone-mcp.exe --transport http).
		if err := runServe(args); err != nil {
			fatalf("%v", err)
		}
	}
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	transport := fs.String("transport", "stdio", "MCP transport: stdio or http (Streamable HTTP)")
	bind := fs.String("bind", "127.0.0.1:8788", "HTTP listen address (non-loopback requires --token)")
	token := fs.String("token", "", "Bearer token for HTTP mode (or SKYPHONE_MCP_TOKEN)")
	readOnly := fs.Bool("read-only", false, "Block all mutating actions (or SKYPHONE_READ_ONLY=true)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	guard := safety.NewGuardFromEnv(*readOnly, *token)
	ctrl := mcp.NewController(guard)
	defer ctrl.Close()

	srv := mcp.NewServer(ctrl, guard)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	switch *transport {
	case "stdio":
		return srv.ServeStdio(ctx, os.Stdin, os.Stdout)
	case "http":
		fmt.Fprintf(os.Stderr, "%s %s listening (Streamable HTTP) on http://%s/mcp (read_only=%v, auth=%v)\n",
			mcp.ServerName, mcp.ServerVersion, *bind, guard.ReadOnly, guard.Token != "")
		return srv.ServeHTTP(ctx, *bind)
	default:
		return fmt.Errorf("unsupported --transport %q (expected stdio or http)", *transport)
	}
}

func runDoctor() error {
	adb := android.DiscoverAdb()
	uia := desktop.NewUIAClient()
	defer uia.Close()

	scrcpyPath := android.CachedServerPath()
	scrcpyOK := scrcpyPath != "" && android.VerifyServerSHA256(scrcpyPath) == nil

	ctx := context.Background()
	var uiaPingOK bool
	var uiaErr string
	if uia.Available() {
		resp, err := uia.Call(ctx, map[string]any{"op": "ping"})
		if err != nil {
			uiaErr = err.Error()
		} else {
			uiaPingOK = resp.OK
		}
	}
	var devs []android.DeviceInfo
	if adb != nil {
		devs, _ = adb.ListDevices(ctx)
	}
	report := map[string]any{
		"server":         mcp.ServerName,
		"version":        mcp.ServerVersion,
		"virtual_screen": desktop.VirtualScreen(),
		"monitors":       desktop.ListMonitors(),
		"window_count":   len(desktop.ListWindows(false)),
		"uia_helper":     uia.HelperPath(),
		"uia_ok":         uiaPingOK,
		"uia_error":      uiaErr,
		"adb": func() string {
			if adb == nil {
				return ""
			}
			return adb.Path
		}(),
		"scrcpy_path":   scrcpyPath,
		"scrcpy_cached": scrcpyOK,
		"android_devs":  devs,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

func runInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	agent := fs.String("agent", "", "Target agent: claude, cursor, codex, or gemini")
	cfgPath := fs.String("path", "", "Optional custom config file path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *agent == "" {
		return fmt.Errorf("--agent is required (claude, cursor, codex, or gemini)")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	res, err := mcp.InstallConfig(mcp.InstallAgent(*agent), exe, *cfgPath, home)
	if err != nil {
		return err
	}
	fmt.Printf("%s: %s -> %s", res.Agent, res.Status, res.Target)
	if res.Backup != "" {
		fmt.Printf(" (backup: %s)", res.Backup)
	}
	fmt.Println()
	return nil
}

func printUsage() {
	fmt.Fprintf(os.Stderr, `%s %s — Unified Windows Desktop + Android slim MCP server (zero Skydive/OAuth required)

Usage:
  skyphone-mcp [serve] [--transport stdio|http] [--bind 127.0.0.1:8788] [--token <secret>] [--read-only]
  skyphone-mcp doctor
  skyphone-mcp install --agent claude|cursor|codex|gemini [--path <config>]
  skyphone-mcp prefetch-scrcpy
  skyphone-mcp version

Env vars:
  SKYPHONE_ADB             Path to adb executable
  SKYPHONE_SCRCPY_SERVER   Path to scrcpy-server-v%s jar
  SKYPHONE_UIA_HELPER      Path to skyphone-uia.exe helper
  SKYPHONE_READ_ONLY=true  Disable mutating actions
  SKYPHONE_DENY_APPS       Comma-separated blocked app substrings (or "none")
  SKYPHONE_MCP_TOKEN       Bearer token for HTTP mode
`, mcp.ServerName, mcp.ServerVersion, android.ScrcpyVersion)
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "Error: "+format+"\n", a...)
	os.Exit(1)
}
