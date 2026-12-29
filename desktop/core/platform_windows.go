// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-b8297f178e077f95bce3709d

//go:build windows

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func endpoint(session string) string { return `\\.\pipe\herdr-core--` + session + ".sock" }

// Overlapped pipes let the Go poller enforce deadlines even if Core dies mid-frame.
func connect(name string) (stream, error) {
	p, e := syscall.UTF16PtrFromString(name)
	if e != nil {
		return nil, e
	}
	for retry := 0; ; retry++ {
		h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
		if err == nil {
			return os.NewFile(uintptr(h), name), nil
		}
		if err != syscall.Errno(231) || retry >= 12 {
			return nil, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}
func lockStore(name string) (io.Closer, error) {
	p, e := syscall.UTF16PtrFromString(name)
	if e != nil {
		return nil, e
	}
	h, e := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		return nil, e
	}
	return os.NewFile(uintptr(h), name), nil
}
func silent(cmd *exec.Cmd)    { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func pathKey(p string) string { return strings.ToLower(filepath.Clean(p)) }
func shell() []string {
	return []string{filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo", "-NoProfile"}
}
