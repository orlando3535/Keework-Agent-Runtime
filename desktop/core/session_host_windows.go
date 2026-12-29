// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-6ee7f2d2b6cd0c23e2557de3

package main

import (
	"os"
	"syscall"
	"unsafe"
)

var sessionKernel = syscall.NewLazyDLL("kernel32.dll")
var localSession sessionHost

func sessionSocket(id string) (string, func(), error) { return endpoint(id), func() {}, nil }
func serveSessionHost(_ string) int                   { return 2 }

func sessionPeer(c stream, pid int) bool {
	f, ok := c.(*os.File)
	if !ok {
		return false
	}
	var peer uint32
	r, _, _ := sessionKernel.NewProc("GetNamedPipeServerProcessId").Call(f.Fd(), uintptr(unsafe.Pointer(&peer)))
	return r != 0 && int(peer) == pid
}

// A non-inheritable job ensures even an abrupt coordinator exit closes
// this private terminal host. Normal shutdown uses the server RPC first.
func ownSession(pid int) func() {
	noop := func() {}
	job, _, _ := sessionKernel.NewProc("CreateJobObjectW").Call(0, 0)
	if job == 0 {
		return noop
	}
	release := func() { syscall.CloseHandle(syscall.Handle(job)) }
	// JOBOBJECT_EXTENDED_LIMIT_INFORMATION on Windows x64.
	if unsafe.Sizeof(uintptr(0)) != 8 {
		release()
		return noop
	}
	var limits [18]uint64
	limits[2] = 0x2000 // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	ok, _, _ := sessionKernel.NewProc("SetInformationJobObject").Call(job, 9, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits))
	if ok == 0 {
		release()
		return noop
	}
	handle, err := syscall.OpenProcess(0x0101, false, uint32(pid))
	if err != nil {
		release()
		return noop
	}
	defer syscall.CloseHandle(handle)
	ok, _, _ = sessionKernel.NewProc("AssignProcessToJobObject").Call(job, uintptr(handle))
	if ok == 0 {
		release()
		return noop
	}
	return release
}
