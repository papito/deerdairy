package app_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/papito/deerdairy/internal/app"
	"github.com/papito/deerdairy/internal/disk/disktest"
	"github.com/papito/deerdairy/internal/securestore"
)

const private = "Zugspitze"

type entry struct{ securestore.Hidden[string] }

func TestLogsNeverShowContent(t *testing.T) {
	hidden := entry{securestore.Hide(private)}
	path := filepath.Join(t.TempDir(), private)
	_, pathErr := os.Open(path)
	_, numberErr := strconv.Atoi(private)
	_, dateErr := time.Parse(time.DateOnly, private)
	syntaxErr := json.Unmarshal([]byte(private), new(int))
	typeErr := json.Unmarshal([]byte(`{"`+private+`":"`+private+`"}`), new(map[string]int))
	wrapped := fmt.Errorf("saving %s: %w", private, pathErr)

	for name, test := range map[string]struct {
		value any
		want  string // a regular expression
	}{
		"content":                     {hidden, `value=\[hidden\]`},
		"content in a struct":         {struct{ Entry entry }{hidden}, `value=\{Entry:\[hidden\]\}`},
		"content in a list":           {[]entry{hidden}, `value=\[\[hidden\]\]`},
		"a path":                      {pathErr, `value="?` + fileNotFound},
		"a new name":                  {os.Rename(path, path+"2"), `value="?` + fileNotFound},
		"a number":                    {numberErr, `value="invalid syntax"`},
		"a date":                      {dateErr, `value=\*time\.ParseError`},
		"JSON that is broken":         {syntaxErr, `value=\*jsontext\.SyntacticError`},
		"JSON of the wrong type":      {typeErr, `value=\*json\.SemanticError`},
		"an error around another":     {wrapped, `value="?` + fileNotFound},
		"several errors":              {errors.Join(fmt.Errorf("%s: %w, %w", private, wrapped, dateErr), fs.ErrClosed), `value="` + fileNotFound + `[^"]*; \*time\.ParseError; file already closed"`},
		"an error around content":     {fmt.Errorf("saving %v: %w", hidden, fs.ErrClosed), `value="file already closed"`},
		"an error with content in it": {contentError{private}, `value=app_test\.contentError`},
		"an error with a code":        {codeError{contentError{private}}, `value="app_test\.codeError 266"`},
		"a program that is not found": {exec.Command(private).Start(), `value="executable file not found in`},
		"an error of the app":         {securestore.ErrDamaged, `value="the journal is damaged"`},
		"an unknown error":            {fmt.Errorf("no entry about the %s", private), `value=\*errors\.errorString`},
		"an address in use":           {listenTwice(t), `value="[^"]*(in use|normally permitted)[^"]*"`},
	} {
		t.Run(name, func(t *testing.T) {
			log, folder := app.StartLog(slog.LevelInfo), t.TempDir()
			slog.Info("direct", "value", test.value)
			slog.Info("in a group", slog.Group("group", "value", test.value))
			slog.With("value", test.value).WithGroup("group").Info("before", "value", test.value)
			open(t, log, folder)
			lines := readLog(t, folder)
			if count := len(regexp.MustCompile(test.want).FindAllString(lines, -1)); count != 4 || strings.Contains(lines, private) {
				t.Errorf("logged\n%s\nwant %s", lines, test.want)
			}
		})
	}
}

type contentError struct{ text string }

func (e contentError) Error() string { return e.text }

// codeError is like SQLite's errors.
type codeError struct{ contentError }

func (codeError) Code() int { return 266 }

func listenTwice(t *testing.T) error {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	_, err = net.Listen("tcp", listener.Addr().String())
	return err
}

func TestLoggedPanicTellsOnlyWhereItHappened(t *testing.T) {
	var none []string
	for name, test := range map[string]struct {
		crash    func(text string)
		wantType string
	}{
		"with a string":            {func(text string) { panic(text) }, "string"},
		"with an error":            {func(text string) { panic(contentError{text}) }, "app_test.contentError"},
		"with content":             {func(text string) { panic(entry{securestore.Hide(text)}) }, "app_test.entry"},
		"by an index out of range": {func(text string) { none[len(text)] = text }, "runtime.boundsError"},
		"during another panic":     {func(text string) { defer func() { panic(contentError{text}) }(); panic(text) }, "app_test.contentError"},
		"in a callback":            {func(text string) { slices.SortFunc([]string{text, text}, func(a, b string) int { panic(a) }) }, "string"},
	} {
		t.Run(name, func(t *testing.T) {
			log, folder := app.StartLog(slog.LevelInfo), t.TempDir()
			open(t, log, folder)
			func() {
				defer func() { app.LogPanic(recover()) }()
				test.crash(private)
			}()
			lines := readLog(t, folder)
			for _, want := range []string{"type=" + test.wantType, "app_test.TestLoggedPanicTellsOnlyWhereItHappened.func", "log_test.go:"} {
				if !strings.Contains(lines, want) {
					t.Errorf("%s is not in the log:\n%s", want, lines)
				}
			}
			for _, unwanted := range []string{private, "app.LogPanic", "0x", filepath.Dir(mustGetwd(t))} {
				if strings.Contains(lines, unwanted) {
					t.Errorf("%s is in the log:\n%s", unwanted, lines)
				}
			}
			if strings.Count(lines, "\n") != 1 {
				t.Errorf("not one line:\n%s", lines)
			}
		})
	}
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	folder, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

func TestLogLevel(t *testing.T) {
	for level, want := range map[slog.Level]string{slog.LevelInfo: "info", slog.LevelDebug: "debug info"} {
		log, folder := app.StartLog(level), t.TempDir()
		open(t, log, folder)
		slog.Debug("debug")
		slog.Info("info")
		if got := strings.Join(messages(t, folder), " "); got != want {
			t.Errorf("logged %q at level %v, want %q", got, level, want)
		}
	}
}

func TestMessagesFromBeforeTheLogIsOpenAreKept(t *testing.T) {
	log, folder := app.StartLog(slog.LevelInfo), filepath.Join(t.TempDir(), "logs")
	slog.Info("first")
	slog.Info("second")
	open(t, log, folder)
	slog.Info("third")
	disktest.CheckOnlyForUser(t, folder)
	disktest.CheckOnlyForUser(t, filepath.Join(folder, logFiles(t, folder)[0]))

	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	slog.Info("fourth")
	if got := messages(t, folder); !slices.Equal(got, []string{"first", "second", "third"}) {
		t.Errorf("logged %q", got)
	}
	log = app.StartLog(slog.LevelInfo)
	open(t, log, folder)
	slog.Info("after another start")
	if got := messages(t, folder); !slices.Equal(got, []string{"first", "second", "third", "after another start"}) {
		t.Errorf("logged %q", got)
	}
}

func TestLogKeepsTheNewestMessagesInThreeFiles(t *testing.T) {
	log, folder := app.StartLog(slog.LevelInfo), t.TempDir()
	open(t, log, folder)
	reader, err := os.Open(filepath.Join(folder, logFiles(t, folder)[0])) // as an editor could
	if err != nil {
		t.Fatal(err)
	}
	const writers, count = 8, 3000
	padding := strings.Repeat("x", 1000)
	var writing sync.WaitGroup
	for writer := range writers {
		writing.Go(func() {
			for number := range count {
				slog.Info(fmt.Sprint(writer, "-", number), "padding", padding)
			}
		})
	}
	writing.Wait()
	if err := errors.Join(reader.Close(), log.Close()); err != nil {
		t.Fatal(err)
	}

	log = app.StartLog(slog.LevelInfo)
	open(t, log, folder)
	for number := range 6000 {
		slog.Info(fmt.Sprint("0-", count+number), "padding", padding)
	}
	names := logFiles(t, folder)
	if len(names) != 3 {
		t.Errorf("files %q", names)
	}
	for i, name := range names {
		info, err := os.Stat(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() > 5_000_000 || i < 2 && info.Size() < 4_990_000 {
			t.Errorf("%s has %d bytes", name, info.Size())
		}
	}

	// No message of a writer may be missing after its first one that is still there.
	next := make(map[string]int)
	for _, message := range messages(t, folder) {
		writer, text, _ := strings.Cut(message, "-")
		number, err := strconv.Atoi(text)
		if err != nil {
			t.Fatalf("a broken message: %q", message)
		}
		if want, found := next[writer]; found && number != want {
			t.Fatalf("message %s-%d comes after %d", writer, number, want-1)
		}
		next[writer] = number + 1
	}
	if next["0"] != count+6000 {
		t.Errorf("the last message of writer 0 is %d", next["0"]-1)
	}
	delete(next, "0")
	for writer, end := range next {
		if end != count {
			t.Errorf("the last message of writer %s is %d", writer, end-1)
		}
	}
}

func TestMessagesAreWrittenOnceTheFolderCanBeUsedAgain(t *testing.T) {
	log, folder := app.StartLog(slog.LevelInfo), t.TempDir()
	disktest.SetRights(t, folder, disktest.ReadingOnly)
	logs := filepath.Join(folder, "logs")
	err := log.Open(logs)
	t.Cleanup(func() { _ = log.Close() })
	slog.Info("meanwhile")
	disktest.SetRights(t, folder, disktest.AllRights)
	if err == nil {
		t.Error("opened a log in a read-only folder")
	}
	slog.Info("later")
	if got := messages(t, logs); !slices.Equal(got, []string{"meanwhile", "later"}) {
		t.Errorf("logged %q", got)
	}
}

func open(t *testing.T, log *app.Log, folder string) {
	t.Helper()
	if err := log.Open(folder); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
}

func logFiles(t *testing.T, folder string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func readLog(t *testing.T, folder string) string {
	t.Helper()
	var lines strings.Builder
	for _, name := range logFiles(t, folder) {
		content, err := os.ReadFile(filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		lines.Write(content)
	}
	return lines.String()
}

var logLine = regexp.MustCompile(`^time=\S+ level=\S+ msg=("[^"]*"|\S+)( padding=x+)?\n$`)

func messages(t *testing.T, folder string) (found []string) {
	t.Helper()
	for line := range strings.Lines(readLog(t, folder)) {
		match := logLine.FindStringSubmatch(line)
		if match == nil {
			t.Fatalf("a broken line: %q", line)
		}
		found = append(found, strings.Trim(match[1], `"`))
	}
	return found
}
