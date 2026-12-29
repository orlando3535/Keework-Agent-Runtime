// Keework Framework 1.0.0 | LicenseRef-Keework-Framework-1.0 | KW-FW-324a3692678a3b5e14ae1f72

//go:build !windows && !linux && !darwin

package main

func sessionPeerPID(_, _ int) bool { return false }
