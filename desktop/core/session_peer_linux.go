// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-7d0f734f7c309a5e89320fb9

package main

import (
	"os"
	"syscall"
)

func sessionPeerPID(fd, pid int) bool {
	peer, err := syscall.GetsockoptUcred(fd, syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	return err == nil && int(peer.Pid) == pid && int(peer.Uid) == os.Geteuid()
}
