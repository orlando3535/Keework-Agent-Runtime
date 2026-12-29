// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-75299add8921bab7021eeb78

//go:build !windows && !linux && !darwin

package main

func sessionPeerPID(_, _ int) bool { return false }
