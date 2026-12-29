// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-bce33cb22843f46995617197

//go:build !windows

package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func sessionPeer(c stream, pid int) bool {
	conn, ok := c.(*net.UnixConn)
	if !ok || pid <= 0 {
		return false
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var matched bool
	err = raw.Control(func(fd uintptr) { matched = sessionPeerPID(int(fd), pid) })
	return err == nil && matched
}

func ownSession(_ int) func() { return func() {} }

func sessionSocket(_ string) (string, func(), error) {
	// A macOS user's TMPDIR (or an app data path) can exceed sun_path.
	// MkdirTemp creates a fresh 0700 directory even in shared /tmp.
	dir, err := os.MkdirTemp("/tmp", "kw-session-")
	if err != nil {
		return "", nil, err
	}
	socket := filepath.Join(dir, "s.sock")
	return socket, func() {
		_ = os.Remove(socket)
		_ = os.Remove(dir)
	}, nil
}

// The only copy of the write end lives in the coordinator. Losing it
// (including on SIGKILL) tells the supervisor to reap its PTY server.
// Unlike Linux's Pdeathsig this works on macOS and isn't thread-bound.
type sessionSupervisor struct {
	input io.WriteCloser
	done  chan struct{}
	ready sessionReady
	retry time.Time
}

type sessionReady struct {
	PID    int
	Socket string
	Error  string
}

var localSession sessionSupervisor

func (s *sessionSupervisor) stop() {
	if s.input != nil {
		_ = s.input.Close()
		<-s.done
		s.input = nil
	}
}

func (s *sessionSupervisor) connect(bin, base string) (*pipe, error) {
	if s.input != nil {
		select {
		case <-s.done:
			s.stop()
		default:
			return openSessionPipe(s.ready.Socket, s.ready.PID)
		}
	}
	if time.Now().Before(s.retry) {
		return nil, errors.New("正在等待本机终端重新连接")
	}
	s.retry = time.Now().Add(5 * time.Second)
	exe, err := os.Executable()
	if err != nil || bin == "" {
		return nil, errors.New("无法确定本机终端组件位置")
	}
	cmd := exec.Command(exe, "session-host", base)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	defer output.Close()
	if err = cmd.Start(); err != nil {
		input.Close()
		return nil, errors.New("无法启动本机终端管理进程")
	}
	// Only accept the PID and endpoint from this child's private pipe.
	done := make(chan struct{})
	s.input, s.done = input, done
	timer := time.AfterFunc(10*time.Second, func() { output.Close() })
	var ready sessionReady
	err = json.NewDecoder(io.LimitReader(output, 4096)).Decode(&ready)
	timer.Stop()
	go func() { _ = cmd.Wait(); close(done) }()
	if err != nil || ready.PID <= 0 || ready.Socket == "" {
		s.stop()
		if ready.Error != "" {
			return nil, errors.New(ready.Error)
		}
		return nil, errors.New("本机终端管理进程启动失败")
	}
	s.ready, s.retry = ready, time.Time{}
	return openSessionPipe(ready.Socket, ready.PID)
}

func serveSessionHost(base string) int {
	bin, err := installedSession()
	if err != nil || bin == "" {
		return 2
	}
	interrupt := make(chan os.Signal, 1)
	// If the coordinator dies during startup, writing the first reply
	// can raise SIGPIPE. Still run host.stop on that path.
	signal.Notify(interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGPIPE, os.Interrupt)
	defer signal.Stop(interrupt)
	out := json.NewEncoder(os.Stdout)
	if info, err := os.Lstat(filepath.Dir(bin)); err != nil || !info.IsDir() {
		_ = out.Encode(sessionReady{Error: "本机终端组件缺失，请检查 Keework 安装文件"})
		return 1
	}
	var host sessionHost
	defer host.stop()
	p, err := host.connect(bin, base)
	if err != nil {
		_ = out.Encode(sessionReady{Error: err.Error()})
		return 1
	}
	p.Close()
	if out.Encode(sessionReady{PID: host.cmd.Process.Pid, Socket: host.socket}) != nil {
		return 1
	}
	disconnected := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		close(disconnected)
	}()
	select {
	case <-host.done:
	case <-disconnected:
	case <-interrupt:
	}
	return 0
}
