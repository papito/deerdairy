//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

var quitSignals = map[string]os.Signal{"Ctrl+C": syscall.SIGINT, "a request to end": syscall.SIGTERM, "a closed terminal": syscall.SIGHUP}

func allowInterrupt(*exec.Cmd) {}

func interrupt(t *testing.T, command *exec.Cmd) {
	t.Helper()
	send(t, command, os.Interrupt)
}

func send(t *testing.T, command *exec.Cmd, signal os.Signal) {
	t.Helper()
	if err := command.Process.Signal(signal); err != nil {
		t.Fatal(err)
	}
}

// Nothing reads from this pipe, so opening it as a log file hangs like a broken disk.
func TestAppEndsInTimeWhileTheLogHangs(t *testing.T) {
	folder := t.TempDir()
	if err := os.Mkdir(filepath.Join(folder, "logs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(folder, "logs", "000001.log"), 0o600); err != nil {
		t.Fatal(err)
	}
	process := start(t, nil, "--data-dir", folder)
	await(t, "the app to claim the folder", func() bool { _, err := os.Stat(filepath.Join(folder, "lock")); return err == nil })
	time.Sleep(200 * time.Millisecond)
	interrupt(t, process.Cmd)
	process.checkEndsInTime(t, 1)
}
