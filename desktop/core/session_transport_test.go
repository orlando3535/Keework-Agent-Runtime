// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-5da66c04b672a652a7cbd6aa

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestPrivateSessionLaunchEnvironment(t *testing.T) {
	t.Setenv("HC_SESSION", "foreign")
	t.Setenv("HC_SOCKET", "foreign.sock")
	t.Setenv("HC_LAUNCHD_DETACH", "foreign-job")
	t.Setenv("HC_LAUNCHD_DIRECT", "0")
	for _, platform := range []string{"darwin", "linux", "windows"} {
		want := map[string]string{"HC_SESSION": "test", "HC_SOCKET": "private.sock"}
		if platform == "darwin" {
			want["HC_LAUNCHD_DIRECT"] = strconv.Itoa(os.Getpid())
		}
		for _, entry := range sessionEnvironment(platform, "test", "private.sock", "account") {
			key, value, _ := strings.Cut(entry, "=")
			if !strings.HasPrefix(strings.ToUpper(key), "HC_") {
				continue
			}
			if expected, ok := want[key]; !ok || value != expected {
				t.Fatalf("unexpected or inherited launch setting for %s", platform)
			}
			delete(want, key)
		}
		if len(want) != 0 {
			t.Fatalf("missing launch settings for %s", platform)
		}
	}
}

func TestSessionDiagnosticRedaction(t *testing.T) {
	cause := &os.PathError{Op: "exec", Path: "private-path", Err: syscall.EACCES}
	t.Setenv("KEEWORK_SESSION_DIAGNOSTICS", "")
	if err := sessionStartupError("failed", "exec", cause, nil); err.Error() != "failed" {
		t.Fatal("unexpected diagnostics outside CI")
	}
	t.Setenv("KEEWORK_SESSION_DIAGNOSTICS", "1")
	message := sessionStartupError("failed", "exec", cause, nil).Error()
	if !strings.Contains(message, "exec errno=") || strings.Contains(message, cause.Path) {
		t.Fatal("missing stage or unredacted diagnostic")
	}
}

func TestSessionBinaryPreference(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "herdr-core.exe")
	current := filepath.Join(dir, "Keework-Session.exe")
	if got := sessionBinary(dir); got != current {
		t.Fatalf("missing preferred binary path: %s", got)
	}
	if err := os.WriteFile(legacy, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := sessionBinary(dir); got != legacy {
		t.Fatalf("legacy cache path: %s", got)
	}
	if err := os.WriteFile(current, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := sessionBinary(dir); got != current {
		t.Fatalf("preferred binary path: %s", got)
	}
}
