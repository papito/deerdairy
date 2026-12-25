// Command speed measures how fast this computer opens and changes a full-size journal. To build it for another
// computer, set GOOS and GOARCH:
//
//	GOOS=windows GOARCH=amd64 go build -o speed.exe ./internal/speed
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const (
	entries      = 50_000
	pastVersions = 10_000
	averageWords = 300

	checkLimit = 3 * time.Second
	saveLimit  = 100 * time.Millisecond

	// SQLite flushes its rollback journal twice, the database once and, except on Windows, the folder twice.
	flushesPerSave = 5
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	if err := run(ctx); err != nil {
		if ctx.Err() != nil {
			err = errors.New("stopped before the measurement was finished")
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) (err error) {
	// The system's temporary folder can be in memory, which would make saving look too fast.
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	folder, err := os.MkdirTemp(home, "deerdairy-speed-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(folder)) }()
	fmt.Println("Measuring. This can take a few minutes. Temporary folder, deleted at the end:", folder)
	found, err := measure(ctx, folder)
	if err != nil {
		return err
	}
	fmt.Print(found)
	return nil
}

type speed struct {
	passphraseKey, check, save, flush, changePassphrase timing
}

type timing struct{ median, average, slowest time.Duration }

func (s speed) String() string {
	round := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
	return fmt.Sprintf(`%d entries and %d past versions on %s/%s with %d processors
Turn the passphrase into a key: %v
Check and read all records:     %v (limit %v)
Save an entry:                  %v (limit %v), slowest %v
Flush a new file to the disk:   %v on average (a save needs up to %d flushes)
Change the passphrase:          %v
The passphrase was changed only once. The other times, except the slowest save, are medians of several runs.
`, entries, pastVersions, runtime.GOOS, runtime.GOARCH, runtime.NumCPU(),
		round(s.passphraseKey.median), round(s.check.median), checkLimit, round(s.save.median), saveLimit, round(s.save.slowest),
		round(s.flush.average), flushesPerSave, round(s.changePassphrase.median))
}

func measure(ctx context.Context, folder string) (found speed, err error) {
	paths := securestore.Paths{Database: filepath.Join(folder, "journal.db"), Attachments: filepath.Join(folder, "attachments")}
	passphrase, err := securestore.NewPassphrase("a passphrase for measuring")
	if err != nil {
		return found, err
	}
	recoveryKey := securestore.NewRecoveryKey()
	store, err := securestore.Create(ctx, paths, passphrase, &recoveryKey, securestore.ContentVersion{Number: 1, OldestApp: "1.0.0"}, time.Now())
	if err != nil {
		return found, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	open := func(secret securestore.Secret) func() error {
		return func() error {
			opened, err := journal.Open(ctx, paths, secret, time.Now())
			if err != nil {
				return err
			}
			return opened.Close()
		}
	}

	// The journal is still empty, so nearly all of the time goes into making the key.
	if err := repeat(3, task{&found.passphraseKey, open(passphrase)}); err != nil {
		return found, err
	}

	ids := make([]securestore.ID, entries+pastVersions)
	if err := store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
		for i := range ids {
			ids[i] = securestore.NewID()
			content := entry()
			if i >= entries {
				content = pastVersion(ids[i-entries])
			}
			if err := tx.Put(ids[i], "2026-12-24", content); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return found, err
	}
	// The recovery key avoids the slow step of turning a passphrase into a key.
	if err := repeat(5, task{&found.check, open(recoveryKey)}); err != nil {
		return found, err
	}
	save := func() error {
		return store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
			return tx.Put(ids[rand.IntN(entries)], "2026-12-24", entry())
		})
	}
	if err := repeat(100, task{&found.save, save}, task{&found.flush, func() error { return flushNewFile(folder) }}); err != nil {
		return found, err
	}
	err = repeat(1, task{&found.changePassphrase, func() error { return store.ChangePassphrase(ctx, passphrase, passphrase) }})
	return found, err
}

// flushNewFile writes about as much data as a save writes per flush.
func flushNewFile(folder string) error {
	file, err := os.CreateTemp(folder, "")
	if err != nil {
		return err
	}
	_, err = file.Write(make([]byte, 64<<10))
	return errors.Join(err, file.Sync(), file.Close(), os.Remove(file.Name()))
}

type task struct {
	result *timing
	run    func() error
}

// repeat alternates between the tasks, so that a temporary slowdown of the computer affects all of them.
func repeat(times int, tasks ...task) error {
	taken := make([][]time.Duration, len(tasks))
	for range times {
		for i, task := range tasks {
			start := time.Now()
			if err := task.run(); err != nil {
				return err
			}
			taken[i] = append(taken[i], time.Since(start))
		}
	}
	for i, task := range tasks {
		slices.Sort(taken[i])
		var total time.Duration
		for _, duration := range taken[i] {
			total += duration
		}
		*task.result = timing{taken[i][times/2], total / time.Duration(times), taken[i][times-1]}
	}
	return nil
}

func entry() []byte {
	return fmt.Appendf(nil, `{"kind":"entry","date":"2026-%02d-%02d","created":"2026-12-24T21:15:00-05:00",%s}`, 1+rand.IntN(12), 1+rand.IntN(28), written())
}

func pastVersion(entry securestore.ID) []byte {
	return fmt.Appendf(nil, `{"kind":"past version","entry":"%s","kept":%q,%s}`, entry, time.Now().Format(time.RFC3339), written())
}

func written() []byte {
	words := strings.Fields("a quiet day at the lake with three herons and rain on the roof while we drink tea and wait for friends from the city")
	content := []byte(`"text":"`)
	for range averageWords/3 + rand.IntN(averageWords*4/3) {
		content = append(content, words[rand.IntN(len(words))]...)
		content = append(content, ' ')
	}
	return append(content, `","dialect":"commonmark-0.31.2+strikethrough+tasklist","tags":[],"attachments":[],"edited":"2026-12-24T21:15:00-05:00"`...)
}
