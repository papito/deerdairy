package main

import (
	"os"
	"os/exec"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// Windows can send only this one to another process without ending the test too.
var quitSignals = map[string]os.Signal{"Ctrl+Break": syscall.SIGINT}

func send(t *testing.T, command *exec.Cmd, _ os.Signal) {
	t.Helper()
	interrupt(t, command)
}

// allowInterrupt gives the process its own group, because an interrupt goes to a whole group.
func allowInterrupt(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

func interrupt(t *testing.T, command *exec.Cmd) {
	t.Helper()
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(command.Process.Pid)); err != nil {
		t.Fatal(err)
	}
}
