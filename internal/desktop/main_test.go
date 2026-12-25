package desktop

import (
	"os"
	"strings"
	"testing"
	"time"
)

// These variables make the test program behave like a browser. No test may open the real one.
const (
	reportVariable = "DEERDAIRY_TEST_REPORT" // the file that gets the browser's arguments
	endVariable    = "DEERDAIRY_TEST_END"
)

func TestMain(m *testing.M) {
	report := os.Getenv(reportVariable)
	if report == "" {
		os.Exit(m.Run())
	}
	if err := os.WriteFile(report, []byte(strings.Join(os.Args[1:], "\n")), 0o600); err != nil {
		os.Exit(1)
	}
	switch os.Getenv(endVariable) {
	case "fails":
		os.Exit(3)
	case "late":
		time.Sleep(5 * time.Second)
	}
}
