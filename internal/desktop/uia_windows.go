//go:build windows

package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// UIAElement describes a Windows UI Automation node returned by skyphone-uia.exe.
type UIAElement struct {
	ID       int      `json:"id"`
	Depth    int      `json:"d"`
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	AutoID   string   `json:"auto_id"`
	Bounds   [4]int   `json:"bounds"`
	CX       int      `json:"cx"`
	CY       int      `json:"cy"`
	Enabled  bool     `json:"enabled"`
	Value    string   `json:"value,omitempty"`
	Patterns []string `json:"patterns,omitempty"`
}

// UIAResponse is the generic response from skyphone-uia.exe.
type UIAResponse struct {
	OK       bool         `json:"ok"`
	Error    string       `json:"error,omitempty"`
	HWND     uint64       `json:"hwnd,omitempty"`
	Count    int          `json:"count,omitempty"`
	Elements []UIAElement `json:"elements,omitempty"`
	Element  *UIAElement  `json:"element,omitempty"`
	Invoked  bool         `json:"invoked,omitempty"`
	Method   string       `json:"method,omitempty"`
}

// UIAClient manages a warm persistent skyphone-uia.exe JSON-lines worker.
type UIAClient struct {
	helperPath string
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	stdout     *bufio.Reader
}

// NewUIAClient finds skyphone-uia.exe next to the current binary (or SKYPHONE_UIA_HELPER).
func NewUIAClient() *UIAClient {
	path := os.Getenv("SKYPHONE_UIA_HELPER")
	if path == "" {
		if exe, err := os.Executable(); err == nil {
			cand := filepath.Join(filepath.Dir(exe), "skyphone-uia.exe")
			if _, stErr := os.Stat(cand); stErr == nil {
				path = cand
			}
		}
	}
	return &UIAClient{helperPath: path}
}

// Available reports whether skyphone-uia.exe exists.
func (c *UIAClient) Available() bool {
	if c == nil || c.helperPath == "" {
		return false
	}
	_, err := os.Stat(c.helperPath)
	return err == nil
}

// HelperPath returns the resolved helper binary path.
func (c *UIAClient) HelperPath() string {
	if c == nil {
		return ""
	}
	return c.helperPath
}

// Close terminates the warm worker cleanly.
func (c *UIAClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.killLocked()
}

func (c *UIAClient) killLocked() {
	if c.stdin != nil {
		_ = c.stdin.Close()
		c.stdin = nil
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
		_ = c.cmd.Wait()
	}
	c.cmd = nil
	c.stdout = nil
}

func (c *UIAClient) ensureStartedLocked() error {
	if c.cmd != nil && c.stdin != nil && c.stdout != nil {
		return nil
	}
	if !c.Available() {
		return fmt.Errorf("UI Automation helper skyphone-uia.exe not found (set SKYPHONE_UIA_HELPER or run build.ps1)")
	}
	cmd := exec.Command(c.helperPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		_ = in.Close()
		_ = out.Close()
		return fmt.Errorf("failed to start skyphone-uia.exe: %w", err)
	}
	c.cmd = cmd
	c.stdin = in
	c.stdout = bufio.NewReaderSize(out, 64*1024)
	return nil
}

// Call sends one JSON request to the worker with a deadline and restarts on broken pipe/timeout.
func (c *UIAClient) Call(ctx context.Context, req map[string]any) (*UIAResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureStartedLocked(); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	payload = append(payload, '\n')
	if _, err := c.stdin.Write(payload); err != nil {
		// Retry once on dead worker.
		c.killLocked()
		if err := c.ensureStartedLocked(); err != nil {
			return nil, err
		}
		if _, err := c.stdin.Write(payload); err != nil {
			c.killLocked()
			return nil, err
		}
	}

	type readRes struct {
		line []byte
		err  error
	}
	ch := make(chan readRes, 1)
	reader := c.stdout
	go func() {
		l, e := reader.ReadBytes('\n')
		ch <- readRes{line: l, err: e}
	}()

	timeout := 6 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		if d := time.Until(dl); d > 0 && d < timeout {
			timeout = d
		}
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		c.killLocked()
		return nil, ctx.Err()
	case <-timer.C:
		c.killLocked()
		return nil, fmt.Errorf("UI Automation worker timed out after %s", timeout)
	case r := <-ch:
		if r.err != nil {
			c.killLocked()
			return nil, fmt.Errorf("UI Automation worker read failed: %w", r.err)
		}
		var resp UIAResponse
		if err := json.Unmarshal(r.line, &resp); err != nil {
			return nil, fmt.Errorf("invalid UI Automation response: %w", err)
		}
		return &resp, nil
	}
}
