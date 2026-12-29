// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-a10fa5aea587cc68ccfba06d

//go:build !windows

package main

import (
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func endpoint(session string) string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "herdr-core-"+session+".sock")
}
func connect(name string) (stream, error) { return net.DialTimeout("unix", name, time.Second) }
func lockStore(name string) (io.Closer, error) {
	f, e := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if e == nil {
		e = syscall.Flock(int(f.Fd()), syscall.LOCK_NB|syscall.LOCK_EX)
		if e != nil {
			f.Close()
		}
	}
	return f, e
}
func silent(*exec.Cmd)        {}
func pathKey(p string) string { return filepath.Clean(p) }
func shell() []string         { return []string{"/bin/sh"} }
