//go:build !windows

package desktop

import (
	"fmt"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/papito/deerdairy/internal/app"
)

// OpenBrowser opens an address in the writer's browser.
func OpenBrowser(address string) error {
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "/usr/bin/open"
	}
	return start(opener, address)
}

// Some openers end only when the browser does, so a failure is noticed only if it is quick.
const failureTime = 2 * time.Second

func start(program, address string) error {
	command := exec.Command(program, address)
	// Without its own session, the browser could end together with the app when the writer presses Ctrl+C.
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return fmt.Errorf("cannot open the browser: %w", err)
	}
	ended := make(chan error, 1)
	go func() {
		defer app.Recover()
		ended <- command.Wait()
	}()
	select {
	case err := <-ended:
		if err != nil {
			return fmt.Errorf("cannot open the browser: %w", err)
		}
	case <-time.After(failureTime):
	}
	return nil
}
