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

	"github.com/papito/deerdairy/internal/securestore"
)

const (
	entries      = 50_000
	pastVersions = 10_000
	averageWords = 300

	checkLimit = 3 * time.Second
	saveLimit  = 100 * time.Millisecond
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
	passphraseKey, check, save, slowestSave, changePassphrase time.Duration
}

func (s speed) String() string {
	round := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
	return fmt.Sprintf(`%d entries and %d past versions on %s/%s with %d processors
Turn the passphrase into a key: %v
Check all records:              %v (limit %v)
Save an entry:                  %v (limit %v), slowest %v
Change the passphrase:          %v
Each time is the median of several runs, except the slowest save and the passphrase change, which ran once.
`, entries, pastVersions, runtime.GOOS, runtime.GOARCH, runtime.NumCPU(),
		round(s.passphraseKey), round(s.check), checkLimit, round(s.save), saveLimit, round(s.slowestSave), round(s.changePassphrase))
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
			opened, err := securestore.Open(ctx, paths, secret)
			if err != nil {
				return err
			}
			return opened.Close()
		}
	}

	// The journal is still empty, so nearly all of the time goes into making the key.
	if found.passphraseKey, _, err = repeat(3, open(passphrase)); err != nil {
		return found, err
	}

	ids := make([]securestore.ID, entries+pastVersions)
	if err := store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
		for i := range ids {
			ids[i] = securestore.NewID()
			if err := tx.Put(ids[i], "2026-12-24", text()); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return found, err
	}
	// The recovery key avoids the slow step of turning a passphrase into a key.
	if found.check, _, err = repeat(5, open(recoveryKey)); err != nil {
		return found, err
	}
	if found.save, found.slowestSave, err = repeat(100, func() error {
		return store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
			return tx.Put(ids[rand.IntN(len(ids))], "2026-12-24", text())
		})
	}); err != nil {
		return found, err
	}
	found.changePassphrase, _, err = repeat(1, func() error { return store.ChangePassphrase(ctx, passphrase, passphrase) })
	return found, err
}

// repeat returns the median, because other programs can slow down a single run.
func repeat(times int, run func() error) (median, slowest time.Duration, err error) {
	var taken []time.Duration
	for range times {
		start := time.Now()
		if err := run(); err != nil {
			return 0, 0, err
		}
		taken = append(taken, time.Since(start))
	}
	slices.Sort(taken)
	return taken[times/2], taken[times-1], nil
}

func text() []byte {
	words := strings.Fields("a quiet day at the lake with three herons and rain on the roof while we drink tea and wait for friends from the city")
	content := []byte(`"`)
	for range averageWords/3 + rand.IntN(averageWords*4/3) {
		content = append(content, words[rand.IntN(len(words))]...)
		content = append(content, ' ')
	}
	return append(content, '"')
}
