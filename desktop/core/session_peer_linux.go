// Keework Framework 1.0.0 | LicenseRef-Keework-Framework-1.0 | KW-FW-a13a8f7e4eae31ece720441f

package main

import (
	"os"
	"syscall"
)

func sessionPeerPID(fd, pid int) bool {
	peer, err := syscall.GetsockoptUcred(fd, syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	return err == nil && int(peer.Pid) == pid && int(peer.Uid) == os.Geteuid()
}
