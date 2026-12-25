package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
)

// These variables make the test program behave like the app in a second process.
const (
	runVariable   = "DEERDAIRY_TEST_RUN"
	crashVariable = "DEERDAIRY_TEST_CRASH" // holds the value of a panic
)

func TestMain(m *testing.M) {
	if os.Getenv(runVariable) == "" {
		os.Exit(m.Run())
	}
	work := untilStopped
	if value := os.Getenv(crashVariable); value != "" {
		work = func(context.Context) { panic(value) }
	}
	os.Exit(run(os.Args[1:], work))
}

type process struct {
	*exec.Cmd
	output bytes.Buffer
	ended  chan struct{}
}

func start(t *testing.T, environment []string, arguments ...string) *process {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &process{Cmd: exec.CommandContext(t.Context(), program, arguments...), ended: make(chan struct{})}
	p.Stdout, p.Stderr = &p.output, &p.output
	// Even a test that fails must not use the real data folder.
	home := t.TempDir()
	p.Env = append(os.Environ(), runVariable+"=1", "HOME="+home, "XDG_DATA_HOME=", "LOCALAPPDATA="+home)
	p.Env = append(p.Env, environment...)
	allowInterrupt(p.Cmd)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = p.Wait()
		close(p.ended)
	}()
	t.Cleanup(func() {
		_ = p.Process.Kill()
		<-p.ended
		if names, err := os.ReadDir(home); err != nil || len(names) > 0 {
			t.Errorf("the default data folder was used: %v, error: %v", names, err)
		}
	})
	return p
}

func (p *process) running() bool {
	select {
	case <-p.ended:
		return false
	default:
		return true
	}
}

func (p *process) exitCode(t *testing.T) int {
	t.Helper()
	await(t, "the process to end", func() bool { return !p.running() })
	return p.ProcessState.ExitCode()
}

func TestOnlyOneOfSeveralStartsAtOnceKeepsRunning(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "data")
	var copies []*process
	for range 6 {
		copies = append(copies, start(t, nil, "--data-dir", folder))
	}
	await(t, "all but one to end", func() bool {
		copies = slices.DeleteFunc(copies, func(p *process) bool {
			if p.running() {
				return false
			}
			if code := p.ProcessState.ExitCode(); code != 1 {
				t.Errorf("exit code %d\n%s", code, &p.output)
			}
			return true
		})
		return len(copies) <= 1
	})
	if len(copies) == 0 {
		t.Fatal("no copy is running")
	}
	awaitStarts(t, folder, 1)

	if err := copies[0].Process.Kill(); err != nil {
		t.Fatal(err)
	}
	<-copies[0].ended
	await(t, "the lock to disappear", func() bool {
		claim, err := app.ClaimFolder(folder)
		return err == nil && claim.Close() == nil
	})
	start(t, nil, "--data-dir", folder)
	awaitStarts(t, folder, 2)
}

func TestInterruptEndsTheAppCleanly(t *testing.T) {
	folder := t.TempDir()
	settings := filepath.Join(folder, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"port":51234,}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for number := range 2 {
		process := start(t, nil, "--data-dir", folder, "--log-level", "debug", "--no-browser")
		awaitStarts(t, folder, number+1)
		interrupt(t, process.Cmd)
		if code := process.exitCode(t); code != 0 {
			t.Errorf("exit code %d\n%s", code, &process.output)
		}
		if log := readLog(t, folder); strings.Count(log, "msg=quit") != number+1 || strings.Contains(log, folder) {
			t.Errorf("logged\n%s", log)
		}
	}
	if content, err := os.ReadFile(filepath.Join(folder, "settings.damaged.json")); err != nil || string(content) != `{"port":51234,}` {
		t.Errorf("kept %q, error: %v", content, err)
	}
}

func TestCrashIsLoggedWithoutItsValue(t *testing.T) {
	const private = "Zugspitze"
	folder := t.TempDir()
	process := start(t, []string{crashVariable + "=" + private}, "--data-dir", folder)
	if code := process.exitCode(t); code != 2 {
		t.Errorf("exit code %d", code)
	}
	log := readLog(t, folder)
	if !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "TestMain") || strings.Contains(log+process.output.String(), private) {
		t.Errorf("logged\n%s\nprinted\n%s", log, &process.output)
	}
}

func TestWrongFlagsAreRefused(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "data")
	for name, arguments := range map[string][]string{
		"unknown flag":      {"--data-dir", folder, "--unknown"},
		"unknown log level": {"--data-dir", folder, "--log-level", "loud"},
		"empty folder":      {"--data-dir="},
		"an argument":       {"--data-dir", folder, "journal"},
	} {
		process := start(t, nil, arguments...)
		if code := process.exitCode(t); code != 2 || process.output.Len() == 0 {
			t.Errorf("%s: exit code %d\n%s", name, code, &process.output)
		}
	}
	if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the data folder exists, or cannot be examined: %v", err)
	}
}

func TestFolderThatCannotBeUsedIsExplained(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	process := start(t, nil, "--data-dir", file)
	if code := process.exitCode(t); code != 1 || !strings.Contains(process.output.String(), file) {
		t.Errorf("exit code %d\n%s", code, &process.output)
	}
}

func await(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for %s", what)
		}
	}
}

func awaitStarts(t *testing.T, folder string, count int) {
	t.Helper()
	await(t, "a start in the log", func() bool { return strings.Count(readLog(t, folder), "msg=started") == count })
}

func readLog(t *testing.T, folder string) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(folder, "logs"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var log strings.Builder
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(folder, "logs", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		log.Write(content)
	}
	return log.String()
}
