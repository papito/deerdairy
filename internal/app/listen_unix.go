//go:build !windows

package app

import "syscall"

// claimPort has nothing to do, because two sockets can share an address only if both ask for it.
func claimPort(_, _ string, _ syscall.RawConn) error { return nil }
