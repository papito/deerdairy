package app

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/papito/deerdairy/internal/disk"
)

const (
	maxLogSize  = 5_000_000
	maxLogFiles = 3
	maxWaiting  = 100_000 // bytes. Further messages are dropped
)

// Log writes what is logged to files with increasing numbers. No file is ever renamed, because Windows does not allow it
// while another program reads the file.
type Log struct {
	mu      sync.Mutex
	folder  string // empty while the log is closed
	file    *os.File
	size    int64
	waiting []byte // messages that are not in a file yet
}

// StartLog makes the top-level functions of slog write to a new Log. Messages wait in memory until it is opened. An
// error is logged without any text that could quote a path or something the writer typed, so it is safe to log every error.
// An error made with errors.New must have a constant text.
func StartLog(level slog.Level) *Log {
	log := &Log{}
	slog.SetDefault(slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, attribute slog.Attr) slog.Attr {
			if err, isError := attribute.Value.Any().(error); isError {
				attribute.Value = slog.StringValue(describe(err))
			}
			return attribute
		},
	})))
	return log
}

// Open starts writing to a folder. If that fails, each new message tries again.
func (l *Log) Open(folder string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.folder = folder
	return l.writeWaiting()
}

func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.folder = ""
	if l.file == nil {
		return nil
	}
	file := l.file
	l.file = nil
	return file.Close()
}

// Write is for slog.
func (l *Log) Write(message []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.waiting)+len(message) <= maxWaiting {
		l.waiting = append(l.waiting, message...)
	}
	if l.folder == "" {
		return len(message), nil
	}
	return len(message), l.writeWaiting()
}

func (l *Log) writeWaiting() error {
	if l.file == nil || l.size+int64(len(l.waiting)) > maxLogSize {
		if err := l.openFile(); err != nil {
			return err
		}
	}
	// After an error, the next try overwrites what was written.
	if _, err := l.file.WriteAt(l.waiting, l.size); err != nil {
		return err
	}
	l.size += int64(len(l.waiting))
	l.waiting = l.waiting[:0]
	return nil
}

// openFile opens the newest file if the waiting messages fit into it, and otherwise a new one.
func (l *Log) openFile() error {
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	if err := disk.PrivateFolder(l.folder); err != nil {
		return err
	}
	numbers, err := logNumbers(l.folder)
	if err != nil {
		return err
	}
	number := 1
	if len(numbers) > 0 {
		number = slices.Max(numbers)
	}
	for {
		file, err := os.OpenFile(l.path(number), os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		info, err := file.Stat()
		if err == nil && info.Size()+int64(len(l.waiting)) <= maxLogSize {
			l.file, l.size = file, info.Size()
			break
		}
		_ = file.Close()
		if err != nil {
			return err
		}
		number++
	}
	for _, old := range numbers {
		if old <= number-maxLogFiles {
			_ = os.Remove(l.path(old))
		}
	}
	return nil
}

func (l *Log) path(number int) string { return filepath.Join(l.folder, logName(number)) }

func logName(number int) string { return fmt.Sprintf("%06d.log", number) }

func logNumbers(folder string) (numbers []int, err error) {
	entries, err := os.ReadDir(folder)
	for _, entry := range entries {
		number, err := strconv.Atoi(strings.TrimSuffix(entry.Name(), ".log"))
		if err == nil && entry.Name() == logName(number) {
			numbers = append(numbers, number)
		}
	}
	return numbers, err
}

// describe shows the text of an error only if it is known to be constant.
func describe(err error) string {
	kind := fmt.Sprintf("%T", err)
	switch kind {
	case "*errors.errorString", "syscall.Errno":
		return err.Error()
	case "*fmt.wrapError", "*fs.PathError", "*os.LinkError", "*os.SyscallError", "*net.OpError", "*strconv.NumError":
		return describe(errors.Unwrap(err))
	}
	if several, ok := err.(interface{ Unwrap() []error }); ok {
		var causes []string
		for _, cause := range several.Unwrap() {
			causes = append(causes, describe(cause))
		}
		return strings.Join(causes, "; ")
	}
	if coded, ok := err.(interface{ Code() int }); ok { // for example SQLite's errors
		return fmt.Sprint(kind, " ", coded.Code())
	}
	return kind
}

// LogPanic logs where a panic happened and the type of its value, but not the value, which can contain content. It must be
// called from the deferred function that recovers.
func LogPanic(value any) {
	callers := make([]uintptr, 100)
	frames := runtime.CallersFrames(callers[:runtime.Callers(0, callers)])
	var calls []string
	panicked := false
	for more := true; more; {
		var frame runtime.Frame
		frame, more = frames.Next()
		if panicked {
			calls = append(calls, fmt.Sprintf("%s (%s:%d)", frame.Function, filepath.Base(frame.File), frame.Line))
		}
		panicked = panicked || frame.Function == "runtime.gopanic"
	}
	slog.Error("panic", "type", fmt.Sprintf("%T", value), "at", strings.Join(calls, ", "))
}
