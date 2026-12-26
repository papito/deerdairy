//go:build !windows

package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBrowserGetsTheAddressAsItIs(t *testing.T) {
	const address = "http://127.0.0.1:51234/#aZ09-_$(id)`id`;id&id|id>id \"'"
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		program, end string
		fails        bool
	}{
		"a browser that is already running": {program, "", false},
		"a browser that keeps running":      {program, "late", false},
		"a browser that fails":              {program, "fails", true},
		"no browser":                        {filepath.Join(t.TempDir(), "missing"), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			report := filepath.Join(t.TempDir(), "report")
			t.Setenv(reportVariable, report)
			t.Setenv(endVariable, test.end)
			before := time.Now()
			if err := start(test.program, address); (err != nil) != test.fails {
				t.Errorf("got %v", err)
			}
			if took := time.Since(before); took > failureTime+5*time.Second {
				t.Errorf("took %v", took)
			}
			if content, err := os.ReadFile(report); test.program == program && string(content) != address {
				t.Errorf("the browser got %q, error: %v", content, err)
			}
		})
	}
}
