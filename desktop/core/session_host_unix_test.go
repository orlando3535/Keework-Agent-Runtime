// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-66a981a1c204120249cf3a44

//go:build linux || darwin

package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionHostSelection(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "engine", "keework-core")
	dir := filepath.Join(root, "session-local")
	bin := filepath.Join(dir, "Keework-Session")
	t.Setenv("PATH", dir)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if got := managedSessionBinary(exe); got != "" {
		t.Fatalf("development run selected %q", got)
	}
	for distribution, want := range map[string]string{"source": "", "bundled": bin} {
		data := []byte(`{"distribution":"` + distribution + `"}`)
		if err := os.WriteFile(filepath.Join(root, "source.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		if got := managedSessionBinary(exe); got != want {
			t.Fatalf("missing %s binary selected %q", distribution, got)
		}
	}
	if err := os.Remove(filepath.Join(root, "source.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("broken", bin); err != nil {
		t.Fatal(err)
	}
	if managedSessionBinary(exe) != bin {
		t.Fatal("broken bundled host fell back to the developer session")
	}
	var host sessionHost
	if p, err := host.connect(bin, root); err == nil {
		p.Close()
		host.stop()
		t.Fatal("unexpectedly launched a symlink")
	}
	if got := managedSessionBinary(filepath.Join(root, "src", "keework-core")); got != "" {
		t.Fatalf("source executable picked up %q", got)
	}
}

func TestPrivateSessionSocket(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("长 目录 ", 15))
	t.Setenv("TMPDIR", long)
	t.Setenv("XDG_RUNTIME_DIR", long)
	if endpoint("dev") != filepath.Join(long, "herdr-core-dev.sock") {
		t.Fatal("developer endpoint changed")
	}
	path, cleanup, err := sessionSocket("test")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	dir := filepath.Dir(path)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || len(path) >= 104 {
		t.Fatalf("unsafe or too long private session endpoint %q", path)
	}
	server, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.SetUnlinkOnClose(false)
	client, err := connect(path)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if !sessionPeer(client, os.Getpid()) || sessionPeer(client, os.Getpid()+1) || sessionPeer(client, 0) {
		t.Fatal("session peer must be the expected process")
	}
	if err := server.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	first, err := server.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	if p, err := openSessionPipe(path, os.Getpid()+1); err == nil {
		p.Close()
		t.Fatal("accepted another process")
	}
	other, err := server.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	_ = other.SetReadDeadline(time.Now().Add(time.Second))
	if n, err := other.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		t.Fatalf("unverified process received a handshake: n=%d, err=%v", n, err)
	}
	cleanup()
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("private endpoint was not removed: %v", err)
	}
}

func TestSessionLaunchFailureCleanup(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "Keework-Session")
	if err := os.WriteFile(bin, []byte("no executable permission"), 0600); err != nil {
		t.Fatal(err)
	}
	var host sessionHost
	defer host.stop()
	if _, err := host.connect(bin, dir); err == nil {
		t.Fatal("invalid host unexpectedly started")
	}
	if host.socket == "" {
		t.Fatal("test did not reach launch")
	}
	if _, err := os.Lstat(filepath.Dir(host.socket)); !os.IsNotExist(err) {
		t.Fatalf("private directory still exists: %v", err)
	}
}
