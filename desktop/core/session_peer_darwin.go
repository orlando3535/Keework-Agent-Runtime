// Keework Framework 1.0.0 | LicenseRef-Keework-Framework-1.0 | KW-FW-5de09f51ee2b6dab63f73833

package main

import "syscall"

func sessionPeerPID(fd, pid int) bool {
	// Darwin sys/un.h. The standard syscall package omits these constants.
	const solLocal, localPeerPID = 0, 0x002
	peer, err := syscall.GetsockoptInt(fd, solLocal, localPeerPID)
	return err == nil && peer == pid
}
