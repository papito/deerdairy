//go:build !windows

package main

import (
	"os"
	"os/exec"
	"testing"
)

func allowInterrupt(*exec.Cmd) {}

func interrupt(t *testing.T, command *exec.Cmd) {
	t.Helper()
	if err := command.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
}
