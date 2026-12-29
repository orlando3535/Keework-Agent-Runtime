// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-7af25f00b1354b6a5d1d0913

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

type object = map[string]any
type stream interface {
	io.ReadWriteCloser
	SetDeadline(time.Time) error
}
type pipe struct {
	stream
	r           *bufio.Reader
	seq         int
	id, version string
}
type terminal struct {
	Address, Cwd, State, Name string
	Created                   int64 `json:"created_ms"`
	Exit                      *int  `json:"exit_code"`
	PID                       int
	Labels                    map[string]string
	Argv                      []string
	Status                    *struct{ State, Kind, App, Msg string }
	Foreground                *struct{ Cwd, Name string }
}
type listing struct{ Terminals []terminal }

func sessionBinary(dir string) string {
	current := filepath.Join(dir, "Keework-Session.exe")
	// Existing 0.8.3 caches use the original filename. Never use PATH or
	// fall back after an inaccessible, untrusted or broken new host.
	if _, err := os.Lstat(current); os.IsNotExist(err) {
		original := filepath.Join(dir, "herdr-core.exe")
		if info, err := os.Lstat(original); err == nil && info.Mode().IsRegular() {
			return original
		}
	}
	return current
}

func managedSessionBinary(exe string) string {
	if filepath.Base(filepath.Dir(exe)) != "engine" {
		return ""
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(exe)), "session-local")
	if runtime.GOOS == "windows" {
		return sessionBinary(dir)
	}
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		current := filepath.Join(dir, "Keework-Session")
		// Source runs without a bundled binary still use the developer's
		// endpoint. Never fall back for an unreadable or broken host.
		if _, err := os.Lstat(current); !os.IsNotExist(err) {
			return current
		}
		// A missing binary in a complete install is an installation
		// error, not permission to connect to somebody else's terminal.
		data, err := os.ReadFile(filepath.Join(filepath.Dir(dir), "source.json"))
		var meta struct{ Distribution string }
		if err == nil && json.Unmarshal(data, &meta) == nil && meta.Distribution == "bundled" {
			return current
		}
	}
	return ""
}

// Keep the selected endpoint policy for the lifetime of a coordinator.
// Removing an installed host must not silently switch to HC_SOCKET.
var installedSession = sync.OnceValues(func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", errors.New("无法确定本机终端组件位置")
	}
	return managedSessionBinary(exe), nil
})

func dial() (*pipe, error) {
	// A desktop install owns its host. Never attach it to another app's
	// default terminal session or search the user's PATH for a server.
	if len(os.Args) == 3 && os.Args[1] == "serve" {
		host, err := installedSession()
		if err != nil {
			return nil, err
		}
		if host != "" {
			return localSession.connect(host, os.Args[2])
		}
	}
	session := os.Getenv("HC_SESSION")
	if session == "" {
		session = "default"
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`).MatchString(session) {
		return nil, errors.New("无效的 Core 实例名")
	}
	name := os.Getenv("HC_SOCKET")
	if name == "" {
		name = endpoint(session)
	}
	return openSessionPipe(name, 0)
}

var (
	errSessionPeer  = errors.New("无法核对本机终端进程")
	errSessionHello = errors.New("本机终端版本不匹配，请检查安装文件")
)

func openSessionPipe(name string, pid int) (*pipe, error) {
	c, e := connect(name)
	if e != nil {
		return nil, errors.New("本机终端暂未连接，稍后会自动重连")
	}
	if pid != 0 && !sessionPeer(c, pid) {
		c.Close()
		return nil, errSessionPeer
	}
	p := &pipe{stream: c, r: bufio.NewReaderSize(c, 32768)}
	var h struct {
		Core       struct{ ID string }
		Version    string
		Generation int
	}
	if e = p.call("hello", object{"generation": 1}, &h); e != nil || h.Core.ID == "" || h.Generation != 1 {
		p.Close()
		return nil, errSessionHello
	}
	p.id, p.version = h.Core.ID, h.Version
	return p, nil
}

func (p *pipe) call(method string, params object, dest any) error {
	p.seq++
	if err := p.SetDeadline(time.Now().Add(9 * time.Second)); err != nil {
		return err
	}
	if e := json.NewEncoder(p).Encode(object{"jsonrpc": "2.0", "id": p.seq, "method": method, "params": params}); e != nil {
		return e
	}
	for {
		var line []byte
		for {
			chunk, e := p.r.ReadSlice('\n')
			if len(line)+len(chunk) > 16<<20 {
				return errors.New("Core 响应过大")
			}
			line = append(line, chunk...)
			if e == nil {
				break
			}
			if e != bufio.ErrBufferFull {
				return e
			}
		}
		var m struct {
			ID     int
			Method string
			Result json.RawMessage
			Error  *struct {
				Message string
				Data    struct{ Kind string }
			}
		}
		if e := json.Unmarshal(line, &m); e != nil {
			return e
		}
		if m.Method != "" {
			continue
		}
		if m.ID != p.seq {
			return errors.New("Core 响应编号不匹配")
		}
		if m.Error != nil {
			return fmt.Errorf("本机终端 %s · %s", m.Error.Data.Kind, clip(m.Error.Message, 180))
		}
		if dest == nil {
			return nil
		}
		return json.Unmarshal(m.Result, dest)
	}
}
func (p *pipe) list() ([]terminal, error) {
	var out listing
	e := p.call("terminal.list", object{"all": true}, &out)
	return out.Terminals, e
}
func (p *pipe) run(dir string, args []string, name string, labels map[string]string) (terminal, error) {
	var t terminal
	e := p.call("terminal.run", object{"argv": args, "cwd": dir, "labels": labels, "no_parent": true, "outlive_parent": true, "no_notify": true, "size": object{"cols": 108, "rows": 32}}, &t)
	return t, e
}
func (t terminal) sameDir(dir string) bool {
	return pathKey(t.Cwd) == pathKey(dir) && (t.Foreground == nil || t.Foreground.Cwd == "" || pathKey(t.Foreground.Cwd) == pathKey(dir))
}
func (t terminal) phase() string {
	if t.State != "live" {
		return "exited"
	}
	if t.Status != nil && t.Status.State != "" {
		return t.Status.State
	}
	return "live"
}
func (p *pipe) verify(v *Pane, dir string, live bool) (terminal, error) {
	var t terminal
	if v.Core != p.id || v.Address == "" || v.Created == 0 {
		return t, errors.New("原终端不可用，请核对会话")
	}
	e := p.call("terminal.get", object{"terminal": v.Address}, &t)
	if e != nil {
		return t, e
	}
	if !t.sameDir(dir) || t.Address != v.Address || v.Created != t.Created || (live && (t.State != "live" || v.PID != t.PID)) {
		return t, errors.New("终端进程或工作区已变更，已拒绝操作")
	}
	return t, nil
}
func (p *pipe) screen(v *Pane, dir string) (string, error) {
	if _, e := p.verify(v, dir, false); e != nil {
		return "", e
	}
	var out struct{ Text string }
	if e := p.call("terminal.read", object{"terminal": v.Address, "lines": 180}, &out); e != nil {
		return "", e
	}
	if _, e := p.verify(v, dir, false); e != nil {
		return "", e
	}
	s := []rune(strings.TrimSpace(out.Text))
	if len(s) > 24000 {
		s = s[len(s)-24000:]
	}
	return string(s), nil
}
