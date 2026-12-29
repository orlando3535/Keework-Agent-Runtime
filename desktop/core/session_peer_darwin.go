// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-6353340766bb829d0a328ede

package main

import "syscall"

func sessionPeerPID(fd, pid int) bool {
	// Darwin sys/un.h. The standard syscall package omits these constants.
	const solLocal, localPeerPID = 0, 0x002
	peer, err := syscall.GetsockoptInt(fd, solLocal, localPeerPID)
	return err == nil && peer == pid
}
