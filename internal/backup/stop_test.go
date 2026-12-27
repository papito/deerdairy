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

// stopAtStep tells whether this is the second process. There, it also makes the process stop at the step that the test chose, and
// returns the folder of the test.
func stopAtStep(t *testing.T) (folder string, isSecond bool) {
	t.Helper()
	folder, isSecond = os.LookupEnv(folderVariable)
	if !isSecond {
		return "", false
	}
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
	return folder, true
}

// runUntilStep runs the current test in a second process. It returns true if the process has ended before that step.
func runUntilStep(t *testing.T, folder string, step int) (finished bool) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), program, "-test.run", "^"+t.Name()+"$")
	command.Env = append(os.Environ(), folderVariable+"="+folder, stepVariable+"="+strconv.Itoa(step))
	output, err := command.CombinedOutput()
	if err != nil && !bytes.Contains(output, []byte(stoppingMessage)) {
		t.Fatalf("step %d: %v\n%s", step, err, output)
	}
	return err == nil
}

func TestBackupStoppedAtAnyStepIsCompleteOrNotListed(t *testing.T) {
	if folder, second := stopAtStep(t); second {
		if _, err := Make(t.Context(), open(t, pathsIn(folder)), filepath.Join(folder, "backups"), now); err != nil {
			t.Fatal(err)
		}
		return
	}
	if testing.Short() {
		t.Skip("starts a process for each step")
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
		finished = runUntilStep(t, folder, step)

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

func TestMakeOnlyStoppedAtAnyStepLosesNoBackupBeforeThereIsANewOne(t *testing.T) {
	if folder, second := stopAtStep(t); second {
		if err := MakeOnly(t.Context(), open(t, pathsIn(folder)), filepath.Join(folder, "drive"), now, filepath.Join(folder, "data")); err != nil {
			t.Fatal(err)
		}
		return
	}
	if testing.Short() {
		t.Skip("starts a process for each step")
	}

	partly := 0
	for step, finished := 1, false; !finished; step++ {
		folder := t.TempDir()
		paths := newJournal(t, folder)
		roots := []string{filepath.Join(folder, "drive"), filepath.Join(folder, "data")}
		j := open(t, paths)
		for i := range 4 {
			if _, err := Make(t.Context(), j, roots[i/2], now.AddDate(0, 0, i-10)); err != nil {
				t.Fatal(err)
			}
		}
		if err := j.Close(); err != nil {
			t.Fatal(err)
		}
		finished = runUntilStep(t, folder, step)

		j = open(t, paths)
		files := [][]string{checkBackups(t, roots[0], j, recoveryKey), checkBackups(t, roots[1], j, recoveryKey)}
		isMade := slices.Contains(files[0], j.ID().String()+"/"+names[0])
		count := len(files[0]) + len(files[1])
		if !isMade && count != 4 || finished && (!isMade || count != 1) {
			t.Errorf("step %d: left %q", step, files)
		}
		if isMade && count > 1 && count < 5 {
			partly++
		}
		if err := MakeOnly(t.Context(), j, roots[0], now.AddDate(0, 0, 1), roots[1]); err != nil {
			t.Fatal(err)
		}
		want := []string{j.ID().String(), j.ID().String() + "/" + names[1]}
		if first, second := everythingIn(t, roots[0]), everythingIn(t, roots[1]); !slices.Equal(first, want) || !slices.Equal(second, want[:1]) {
			t.Errorf("step %d: when done again, left %q and %q", step, first, second)
		}
		if err := j.Close(); err != nil {
			t.Error(err)
		}
	}
	if partly == 0 {
		t.Error("was never stopped between two backups")
	}
}
