package securestore

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The tests in this file start themselves again as a second process, which is then stopped without any
// chance to clean up, as in a crash. In that process, these variables are set.
const (
	databaseVariable = "SECURESTORE_TEST_DATABASE"
	stepVariable     = "SECURESTORE_TEST_STEP"
	stoppingMessage  = "stopping now"
)

func secondProcess(t *testing.T, paths Paths, step int) *exec.Cmd {
	t.Helper()
	name := "^" + strings.ReplaceAll(regexp.QuoteMeta(t.Name()), "/", "$/^") + "$"
	command := exec.CommandContext(t.Context(), must(os.Executable()), "-test.run", name)
	command.Env = append(os.Environ(), databaseVariable+"="+paths.Database, stepVariable+"="+strconv.Itoa(step))
	return command
}

// inSecondProcess returns the paths that the first process passed on.
func inSecondProcess() (Paths, bool) {
	database, found := os.LookupEnv(databaseVariable)
	return pathsIn(filepath.Dir(filepath.Dir(database))), found
}

// stopAtEachStep runs an operation in a process that stops at its first step, then in one that stops at
// its second step, and so on until the operation finishes. Each process gets its own journal, which is
// checked afterwards. It must be the only thing a test does.
func stopAtEachStep(t *testing.T, start func(*testing.T) Paths, operation func(*testing.T, Paths), check func(t *testing.T, paths Paths, finished bool)) {
	if paths, second := inSecondProcess(); second {
		left := must(strconv.Atoi(os.Getenv(stepVariable)))
		atStep = func() {
			if left--; left == 0 {
				stopThisProcess()
			}
		}
		operation(t, paths)
		return
	}

	for step := 1; ; step++ {
		paths := start(t)
		output, err := secondProcess(t, paths, step).CombinedOutput()
		finished := err == nil
		if !finished && !bytes.Contains(output, []byte(stoppingMessage)) {
			t.Fatalf("step %d: %v\n%s", step, err, output)
		}
		t.Run(fmt.Sprintf("step %d", step), func(t *testing.T) { check(t, paths, finished) })
		if finished {
			if step == 1 {
				t.Error("the operation has no steps")
			}
			return
		}
	}
}

func stopThisProcess() {
	fmt.Println(stoppingMessage)
	if err := must(os.FindProcess(os.Getpid())).Kill(); err != nil {
		panic(err)
	}
	select {}
}

// stopAtRandomTimes runs an endless operation in a second process, which reports each number it has
// finished, and stops it at a random moment. This is repeated on the same journal. After each stop, check
// gets the last number that was reported.
func stopAtRandomTimes(t *testing.T, times int, paths func(*testing.T) Paths, operation func(t *testing.T, paths Paths, report func(int)), check func(t *testing.T, paths Paths, reported int)) {
	if paths, second := inSecondProcess(); second {
		operation(t, paths, func(number int) { fmt.Println(number) })
		return
	}

	journal := paths(t)
	for range times {
		command := secondProcess(t, journal, 0)
		var problems bytes.Buffer
		command.Stderr = &problems
		output := must(command.StdoutPipe())
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		lines := bufio.NewReader(output)
		first, err := lines.ReadString('\n')
		if err != nil {
			_ = command.Wait()
			t.Fatalf("nothing was reported: %v\n%s", err, &problems)
		}
		delay := rand.N(60 * time.Millisecond)
		time.Sleep(delay)
		if err := command.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		rest, err := io.ReadAll(lines)
		if err != nil {
			t.Fatal(err)
		}
		_ = command.Wait()

		numbers := strings.Fields(first + string(rest))
		reported, err := strconv.Atoi(numbers[len(numbers)-1])
		if err != nil {
			t.Fatalf("%v\n%s%s", err, numbers, &problems)
		}
		t.Run(fmt.Sprintf("stopped %v after saving %s", delay, numbers[0]), func(t *testing.T) { check(t, journal, reported) })
	}
}

// saveNumber makes a save that changes, adds and removes records, so that a partly kept save is noticed.
func saveNumber(t *testing.T, store *Store, number int) {
	t.Helper()
	if err := store.Update(t.Context(), testTime.Add(time.Duration(number)*time.Second), func(tx *Tx) error {
		if number > 1 {
			if err := tx.Delete(largeRecord(number - 1)); err != nil {
				return err
			}
		}
		for i := range 5 {
			if err := tx.Put(smallRecord(i), "", quoted(fmt.Sprint(number))); err != nil {
				return err
			}
		}
		return tx.Put(largeRecord(number), "", largeContent(number))
	}); err != nil {
		t.Fatal(err)
	}
}

// Every second save writes a record of 2.5 MB, and the next save deletes it. That is more than SQLite keeps
// in memory, so SQLite changes the database file long before the save ends.
func largeContent(number int) []byte {
	return quoted(strings.Repeat(string(rune('a'+number%26)), 1000+(number+1)%2*2_500_000))
}

func smallRecord(i int) ID { return ID{byte(i), 1} }

func largeRecord(number int) ID { return ID{byte(number), byte(number >> 8), 1} }

// lastNumber returns the number of the last save, after checking that all of that save is there.
func lastNumber(t *testing.T, store *Store) int {
	t.Helper()
	number := int(store.LastChange().Sub(testTime) / time.Second)
	want := map[ID]string{{}: store.LastChange().UTC().String()}
	if number > 0 {
		want[largeRecord(number)] = fmt.Sprintf(`%d "" %s`, number+1, largeContent(number))
		for i := range 5 {
			want[smallRecord(i)] = fmt.Sprintf(`%d "" "%d"`, number+1, number)
		}
	}
	if got := everything(t, store); !maps.Equal(got, want) {
		t.Errorf("the journal is not as save %d left it", number)
	}
	return number
}

func TestSaveStoppedAtAnyStepIsKeptCompletelyOrNotAtAll(t *testing.T) {
	saved := sync.OnceValue(func() []byte {
		paths := newJournal(t)
		store := openJournal(t, paths, sampleKey)
		saveNumber(t, store, 1)
		saveNumber(t, store, 2)
		closeStore(t, store)
		return readFile(t, paths.Database)
	})
	stopAtEachStep(t,
		func(t *testing.T) Paths { return journalFrom(t, saved()) },
		func(t *testing.T, paths Paths) { saveNumber(t, openJournal(t, paths, sampleKey), 3) },
		func(t *testing.T, paths Paths, finished bool) {
			store := openJournal(t, paths, sampleKey)
			if number := lastNumber(t, store); number != 3 && (finished || number != 2) {
				t.Errorf("the journal is as save %d left it", number)
			}
			save(t, store, NewID(), "still works")
		})
}

func TestSavesStoppedAtRandomTimesLoseNothingReported(t *testing.T) {
	stopAtRandomTimes(t, 15, newJournal,
		func(t *testing.T, paths Paths, report func(int)) {
			store := openJournal(t, paths, sampleKey)
			for number := lastNumber(t, store) + 1; ; number++ {
				saveNumber(t, store, number)
				report(number)
			}
		},
		func(t *testing.T, paths Paths, reported int) {
			store := openJournal(t, paths, sampleKey)
			if number := lastNumber(t, store); number != reported && number != reported+1 {
				t.Errorf("found save %d, but %d was reported as done", number, reported)
			}
			closeStore(t, store)
		})
}

func TestCreatingStoppedAtAnyStepLeavesAJournalOrNothing(t *testing.T) {
	stopAtEachStep(t,
		func(t *testing.T) Paths { return pathsIn(t.TempDir()) },
		func(t *testing.T, paths Paths) {
			if err := createSample(paths); err != nil {
				t.Fatal(err)
			}
		},
		checkCreated)
}

func TestCreatingStoppedAtRandomTimesLeavesAJournalOrNothing(t *testing.T) {
	numbered := func(t *testing.T, paths Paths, number int) Paths {
		folder := filepath.Join(filepath.Dir(paths.Database), strconv.Itoa(number))
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		return pathsIn(folder)
	}
	stopAtRandomTimes(t, 10, newJournal,
		func(t *testing.T, paths Paths, report func(int)) {
			for number := 1; ; number++ {
				if err := createSample(numbered(t, paths, number)); err != nil {
					t.Fatal(err)
				}
				report(number)
			}
		},
		func(t *testing.T, paths Paths, reported int) {
			for number := 1; number <= reported+1; number++ {
				created := numbered(t, paths, number)
				checkCreated(t, created, number <= reported)
				if err := os.RemoveAll(filepath.Dir(filepath.Dir(created.Database))); err != nil {
					t.Fatal(err)
				}
			}
		})
}

// checkCreated makes the journal if creating it was stopped too early.
func checkCreated(t *testing.T, paths Paths, finished bool) {
	if _, err := Inspect(paths); finished || !errors.Is(err, ErrNotFound) {
		if err != nil {
			t.Fatal(err)
		}
	} else if err := createSample(paths); err != nil {
		t.Fatal(err)
	}
	store := openJournal(t, paths, sampleKey)
	saveNumber(t, store, 1)
	lastNumber(t, store)
	closeStore(t, store)
}

func TestRepairStoppedAtAnyStepIsKeptCompletelyOrNotAtAll(t *testing.T) {
	stopAtEachStep(t,
		func(t *testing.T) Paths { return damagedJournal(t, false) },
		func(t *testing.T, paths Paths) {
			if err := openJournal(t, paths, sampleKey).Repair(t.Context(), func(tx *Tx) error {
				return errors.Join(tx.Put(changedRecord, "", largeContent(2)), tx.Delete(missingRecord), tx.Delete(intactRecord))
			}); err != nil {
				t.Fatal(err)
			}
		},
		func(t *testing.T, paths Paths, finished bool) {
			store := openJournal(t, paths, sampleKey)
			damage := damageOf(store)
			_, err := store.Record(intactRecord)
			before := len(damage) == 6 && err == nil
			after := len(damage) == 2 && errors.Is(err, ErrNotFound)
			if !after && (finished || !before) {
				t.Errorf("damage %q, reading a dropped record: %v", damage, err)
			}
			closeStore(t, store)
			checkRepairs(t, paths)
		})
}

func TestRestoringAKeySlotStoppedAtAnyStep(t *testing.T) {
	stopAtEachStep(t,
		func(t *testing.T) Paths {
			paths := newJournal(t)
			save(t, openJournal(t, paths, sampleKey), intactRecord, "a text")
			changeDatabase(t, paths, `UPDATE keys_a SET body = x''`)
			return paths
		},
		func(t *testing.T, paths Paths) { openJournal(t, paths, sampleKey) },
		func(t *testing.T, paths Paths, finished bool) {
			for _, canBeRestored := range []bool{!finished, false} {
				store := openJournal(t, paths, sampleKey)
				if got := text(t, store, intactRecord); got != "a text" || store.Damage() != nil || store.KeySlotRestored() && !canBeRestored {
					t.Errorf("got %q, damage %q, restored: %v", got, damageOf(store), store.KeySlotRestored())
				}
				closeStore(t, store)
			}
		})
}
