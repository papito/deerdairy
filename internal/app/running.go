package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/disk"
	"github.com/papito/deerdairy/internal/securestore"
)

// ErrTabOpened means that another copy of the app uses the data folder, and has opened a tab.
var ErrTabOpened = errors.New("the app is already running, and has opened a tab")

var errRunningFile = errors.New("the running file is damaged")

const (
	patience   = 10 * time.Second // longer than the app takes to quit
	retryEvery = 200 * time.Millisecond
)

// ClaimFolderOrOpenTab keeps trying to claim the folder, or to get the copy that has it to open a tab. Trying both also works
// while that copy is starting or quitting. It returns ErrTabOpened after the second, and gives up with ErrRunning.
func ClaimFolderOrOpenTab(ctx context.Context, folder string, openTab func(ctx context.Context, port int, token securestore.Hidden[string]) error) (io.Closer, error) {
	waiting, stop := context.WithTimeout(ctx, patience)
	defer stop()
	for {
		claim, err := ClaimFolder(folder)
		if !errors.Is(err, ErrRunning) {
			return claim, err
		}
		if port, token, err := readRunning(folder); err == nil && openTab(waiting, port, token) == nil {
			return nil, ErrTabOpened
		}
		select {
		case <-waiting.Done():
			if ctx.Err() != nil {
				return nil, context.Cause(ctx)
			}
			return nil, fmt.Errorf("%w, but it did not open a tab", ErrRunning)
		case <-time.After(retryEvery):
		}
	}
}

// The running file tells other copies of the app how to ask this one for a tab. It exists only while the server answers.
const runningName = "running"

func writeRunning(folder string, port int, token securestore.Hidden[string]) error {
	return disk.Replace(filepath.Join(folder, runningName), fmt.Appendf(nil, "%d %s", port, token.Reveal()))
}

func readRunning(folder string) (port int, token securestore.Hidden[string], err error) {
	// On Windows, a file opened through a Root can be removed and replaced while it is open.
	root, err := os.OpenRoot(folder)
	if err != nil {
		return 0, token, err
	}
	defer func() { _ = root.Close() }()
	content, err := root.ReadFile(runningName)
	if err != nil {
		return 0, token, err
	}
	number, text, _ := strings.Cut(string(content), " ")
	if port, err = strconv.Atoi(number); err != nil {
		return 0, token, errRunningFile
	}
	return port, securestore.Hide(text), nil
}

func removeRunning(folder string) {
	if err := os.Remove(filepath.Join(folder, runningName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Error("could not remove the running file", "error", err)
	}
}
