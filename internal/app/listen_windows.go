package app

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

// exclusiveAddress is SO_EXCLUSIVEADDRUSE.
const exclusiveAddress = ^windows.SO_REUSEADDR

// claimPort keeps other programs from listening at the same address, which Windows allows otherwise.
func claimPort(_, _ string, connection syscall.RawConn) error {
	var err error
	controlErr := connection.Control(func(socket uintptr) {
		err = windows.SetsockoptInt(windows.Handle(socket), windows.SOL_SOCKET, exclusiveAddress, 1)
	})
	return errors.Join(controlErr, err)
}
