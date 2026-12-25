package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

// This registers the test program for its own kind of address, so that Windows starts it instead of a browser.
func TestBrowserGetsTheAddressAsItIs(t *testing.T) {
	const (
		scheme  = "deerdairy-test"
		address = scheme + "://127.0.0.1:51234/#aZ09-_&calc|calc%PATH%"
	)
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(t.TempDir(), "report")
	t.Setenv(reportVariable, report)
	root := `Software\Classes\` + scheme
	t.Cleanup(func() {
		for _, name := range []string{`\shell\open\command`, `\shell\open`, `\shell`, ``} {
			if err := registry.DeleteKey(registry.CURRENT_USER, root+name); err != nil {
				t.Error(err)
			}
		}
	})
	for _, value := range [][3]string{{``, `URL Protocol`, ``}, {`\shell\open\command`, ``, `"` + program + `" "%1"`}} {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, root+value[0], registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(key.SetStringValue(value[1], value[2]), key.Close()); err != nil {
			t.Fatal(err)
		}
	}

	if err := OpenBrowser(address); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		content, err := os.ReadFile(report)
		if got := strings.TrimSpace(string(content)); got == address {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the browser got %q, error: %v", got, err)
		}
	}
}
