package backup

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

// The test in this file starts itself again as a second process, which is then stopped without any chance to clean up, as in
// a crash. In that process, these variables are set.
const (
	folderVariable  = "BACKUP_TEST_FOLDER"
	stepVariable    = "BACKUP_TEST_STEP"
	stoppingMessage = "stopping now"
)

func TestBackupStoppedAtAnyStepIsCompleteOrNotListed(t *testing.T) {
	if folder, second := os.LookupEnv(folderVariable); second {
		last, err := strconv.Atoi(os.Getenv(stepVariable))
		if err != nil {
			t.Fatal(err)
		}
		doAtSteps(t, func(step int) {
			if step == last {
				fmt.Println(stoppingMessage)
				process, err := os.FindProcess(os.Getpid())
				if err == nil {
					err = process.Kill()
				}
				if err != nil {
					panic(err)
				}
				select {}
			}
		})
		if _, err := Make(t.Context(), open(t, pathsIn(folder)), filepath.Join(folder, "backups"), now); err != nil {
			t.Fatal(err)
		}
		return
	}
	if testing.Short() {
		t.Skip("starts a process for each step")
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for step, finished := 1, false; !finished; step++ {
		folder := t.TempDir()
		paths, root := newJournal(t, folder), filepath.Join(folder, "backups")
		j := open(t, paths)
		// The process deletes this backup after it has made another one on the same day.
		if _, err := Make(t.Context(), j, root, now.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		if err := j.Close(); err != nil {
			t.Fatal(err)
		}
		command := exec.CommandContext(t.Context(), program, "-test.run", "^"+t.Name()+"$")
		command.Env = append(os.Environ(), folderVariable+"="+folder, stepVariable+"="+strconv.Itoa(step))
		output, err := command.CombinedOutput()
		finished = err == nil
		if !finished && !bytes.Contains(output, []byte(stoppingMessage)) {
			t.Fatalf("step %d: %v\n%s", step, err, output)
		}

		j = open(t, paths)
		if left, err := filepath.Glob(filepath.Join(filepath.Dir(paths.Database), "*.tmp*")); err != nil || left != nil {
			t.Errorf("step %d: next to the journal: %q, %v", step, left, err)
		}
		listed := checkBackups(t, root, j, recoveryKey)
		if len(listed) == 0 || len(listed) > 2 || finished && len(listed) != 1 {
			t.Errorf("step %d: listed %q", step, listed)
		}
		if _, err := Make(t.Context(), j, root, now.AddDate(0, 0, 1)); err != nil {
			t.Fatal(err)
		}
		want := append([]string{j.ID().String()}, checkBackups(t, root, j, recoveryKey)...)
		slices.Sort(want)
		if got := everythingIn(t, root); !slices.Equal(got, want) || len(want) != 3 {
			t.Errorf("step %d: after the next backup, the root holds %q, want %q", step, got, want)
		}
		if err := j.Close(); err != nil {
			t.Error(err)
		}
	}
}
