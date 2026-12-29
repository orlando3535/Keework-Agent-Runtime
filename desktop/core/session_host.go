// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-849c66713747f7c6f97d3483

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// All calls run in the coordinator's serialized request loop. The waiter
// communicates only through done, including during account changes.
type sessionHost struct {
	cmd     *exec.Cmd
	socket  string
	done    chan struct{}
	retry   time.Time
	release func()
}

func closeSessionHost() { localSession.stop() }

func sessionEnvironment(platform, id, socket, base string) []string {
	var env []string
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "HC_") {
			env = append(env, v)
		}
	}
	if platform == "darwin" {
		// In 0.1.23, serve normally hands off to launchd and exits 0.
		// macos_launchd::prepare_core checks and consumes this exact
		// immediate parent PID. Keep the supervised child as the peer.
		env = append(env, "HC_LAUNCHD_DIRECT="+strconv.Itoa(os.Getpid()))
	}
	return append(env, "HC_SESSION="+id, "HC_SOCKET="+socket,
		"XDG_STATE_HOME="+filepath.Join(base, "terminal-state"),
		"XDG_CONFIG_HOME="+filepath.Join(base, "terminal-config"))
}

// CI diagnostics never include paths, process output or environment values.
func sessionStartupError(message, stage string, cause error, state *os.ProcessState) error {
	if os.Getenv("KEEWORK_SESSION_DIAGNOSTICS") != "1" {
		return errors.New(message)
	}
	var errno syscall.Errno
	if errors.As(cause, &errno) {
		stage += fmt.Sprintf(" errno=%d", errno)
	}
	if state != nil {
		stage += " " + state.String()
	}
	return fmt.Errorf("%s [session %s]", message, stage)
}

func (h *sessionHost) stop() {
	if h.cmd == nil {
		return
	}
	defer func() { h.release(); h.cmd = nil; h.done = nil; h.socket = "" }()
	select {
	case <-h.done:
		return
	default:
	}
	if p, e := openSessionPipe(h.socket, h.cmd.Process.Pid); e == nil {
		_ = p.call("server.stop", object{}, nil)
		p.Close()
	}
	select {
	case <-h.done:
	case <-time.After(2 * time.Second):
		if h.cmd.Process.Kill() == nil {
			<-h.done
		}
	}
}

func (h *sessionHost) connect(bin, base string) (*pipe, error) {
	if h.cmd != nil {
		select {
		case <-h.done:
			h.stop()
		default:
			return openSessionPipe(h.socket, h.cmd.Process.Pid)
		}
	}
	if time.Now().Before(h.retry) {
		return nil, errors.New("正在等待本机终端重新连接")
	}
	h.retry = time.Now().Add(5 * time.Second)
	if info, e := os.Lstat(bin); e != nil || !info.Mode().IsRegular() {
		return nil, errors.New("本机终端组件缺失，请检查 Keework 安装文件")
	}
	id := "kw-" + uid()
	socket, cleanup, err := sessionSocket(id)
	if err != nil {
		return nil, sessionStartupError("无法创建本机终端专用连接目录", "socket-dir", err, nil)
	}
	h.socket = socket
	cmd := exec.Command(bin, "serve")
	cmd.Dir = base
	silent(cmd)
	cmd.Env = sessionEnvironment(runtime.GOOS, id, h.socket, base)
	if err := cmd.Start(); err != nil {
		cleanup()
		return nil, sessionStartupError("无法启动本机终端，请检查当前用户的运行权限", "exec", err, nil)
	}
	h.cmd = cmd
	done := make(chan struct{})
	h.done = done
	h.release = ownSession(cmd.Process.Pid)
	go func() {
		_ = cmd.Wait()
		cleanup()
		close(done)
	}()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(65 * time.Millisecond)
	defer tick.Stop()
	stage := "starting"
	for {
		select {
		case <-tick.C:
			p, err := openSessionPipe(h.socket, cmd.Process.Pid)
			switch err {
			case nil:
				h.retry = time.Time{}
				return p, nil
			case errSessionPeer:
				stage = "peer-pid"
			case errSessionHello:
				stage = "hello"
			default:
				stage = "connect"
			}
		case <-done:
			h.stop()
			return nil, sessionStartupError("本机终端启动失败，请检查安装目录及运行权限", stage, nil, cmd.ProcessState)
		case <-deadline.C:
			h.stop()
			return nil, sessionStartupError("本机终端启动超时，稍后会自动重连", stage, nil, nil)
		}
	}
}
