package delegation

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/mark3labs/mcp-go/server"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
	"github.com/raulaguila/opcode/internal/localstate"
)

// PluginSocket preserves existing paths when possible. For long project
// names use a per-user private directory and a 128-bit digest of stateDir.
func PluginSocket(state, home string) (string, error) {
	addr := filepath.Join(state, "plugin.sock")
	if len(addr) < 108 {
		return addr, nil
	}
	sum := sha256.Sum256([]byte(filepath.Clean(state)))
	addr = filepath.Join(home, ".opcode", "sockets", fmt.Sprintf("%x.sock", sum[:16]))
	if !filepath.IsAbs(home) || len(addr) >= 108 {
		return "", fmt.Errorf("plugin socket exceeds 107 bytes; use a shorter private stateDir")
	}
	return addr, nil
}
func privatePluginDirectory(dir string) error {
	root, err := localstate.OpenPrivateRoot(dir, true)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("plugin state and socket directories must be private (0700)")
	}
	return nil
}

// Each chat has a separate stdio session. A private Unix socket lets both
// clients talk to the same task owner without taking a second state lock.
func LocalPlugin(ctx context.Context, path string, host bool) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("local plugin requires Linux")
	}
	c, err := Load(path)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	addr, err := PluginSocket(c.State, home)
	if err != nil {
		return err
	}
	if err := privatePluginDirectory(c.State); err != nil {
		return err
	}
	if filepath.Dir(addr) != c.State {
		if err := privatePluginDirectory(filepath.Dir(addr)); err != nil {
			return err
		}
	}
	if host {
		return servePlugin(ctx, c, addr)
	}
	conn, err := dialPlugin(ctx, path, addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	go func() { _, _ = io.Copy(conn, os.Stdin); _ = conn.(*net.UnixConn).CloseWrite() }()
	_, err = io.Copy(os.Stdout, conn)
	return err
}

func dialPlugin(ctx context.Context, path, addr string) (net.Conn, error) {
	unlock, err := localstate.LockFile(addr)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if conn, err := net.DialTimeout("unix", addr, time.Second); err == nil {
		return conn, nil
	}
	bin, err := os.Executable()
	if err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("/usr/bin/setsid", bin, "plugin", "host", "--config", abs)
	cmd.Dir = "/"
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	cfg, err := Load(abs)
	if err != nil {
		return nil, err
	}
	agent, err := cfg.agentSettings()
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{"OPCODE_ADMIN_TOKEN": cfg.AdminListen != "", "OPCODE_WEBHOOK_SECRET": cfg.Webhook != "", coderKey(agent, ""): true}
	for _, p := range cfg.Projects {
		keys[coderKey(agent, p.ComplexModel)] = true
	}
	for key, enabled := range keys {
		if !enabled || key == "" {
			continue
		}
		if v := os.Getenv(key); v != "" {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	if err := localstate.WriteBytes(addr+".log", nil); err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(addr+".log", os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	defer logFile.Close()
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for range 150 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-done:
			return nil, fmt.Errorf("plugin host stopped; check %s.log", addr)
		case <-time.After(50 * time.Millisecond):
			if conn, err := net.DialTimeout("unix", addr, time.Second); err == nil {
				return conn, nil
			}
		}
	}
	return nil, fmt.Errorf("plugin startup timed out; check %s.log", addr)
}

func servePlugin(ctx context.Context, c Config, addr string) error {
	if !shell.SandboxActive() || shell.AlreadySandboxed() || shell.SandboxProblem() != nil {
		return fmt.Errorf("working Bubblewrap isolation required")
	}
	d, err := New(ctx, c)
	if err != nil {
		return err
	}
	defer d.Close()
	if info, err := os.Lstat(addr); err == nil && info.Mode()&os.ModeSocket != 0 {
		if err := os.Remove(addr); err != nil {
			return err
		}
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: addr, Net: "unix"})
	if err != nil {
		return err
	}
	defer ln.Close()
	var clients atomic.Int32
	for ctx.Err() == nil {
		_ = ln.SetDeadline(time.Now().Add(time.Minute))
		conn, err := ln.AcceptUnix()
		if err != nil {
			if os.IsTimeout(err) {
				d.mu.Lock()
				idle := len(d.jobs) == 0 && clients.Load() == 0
				d.mu.Unlock()
				if idle {
					return nil
				}
				continue
			}
			return err
		}
		clients.Add(1)
		go func() {
			defer clients.Add(-1)
			defer conn.Close()
			_ = server.NewStdioServer(d.MCP()).Listen(ctx, conn, conn)
		}()
	}
	return ctx.Err()
}
