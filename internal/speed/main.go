// Command speed measures how fast this computer opens, changes, searches, backs up and exports a full-size journal. To build it for
// another computer, set GOOS and GOARCH:
//
//	GOOS=windows GOARCH=amd64 go build -o speed.exe ./internal/speed
package main

import (
	"context"
	"encoding/json/v2"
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

	"github.com/papito/deerdairy/internal/export"
	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

const (
	entries      = 50_000
	pastVersions = 10_000
	averageWords = 300
	tags         = 100

	checkLimit    = 3 * time.Second
	saveLimit     = 100 * time.Millisecond
	questionLimit = 50 * time.Millisecond
	searchLimit   = 200 * time.Millisecond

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
	passphraseKey, check, save, flush, changePassphrase, export timing
	// stopExport is the time from stopping an export halfway until its files are gone.
	stopExport time.Duration
	inDays     []inDays
	inUse      inUse
}

type timing struct{ median, average, slowest time.Duration }

func (s speed) String() string {
	round := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
	report := fmt.Sprintf(`%d entries and %d past versions on %s/%s with %d processors
Turn the passphrase into a key: %v
Check and read all records:     %v (limit %v)
Save an entry:                  %v (limit %v), slowest %v
Flush a new file to the disk:   %v on average (a save needs up to %d flushes)
Change the passphrase:          %v
Export all entries:             %v
Stop an export halfway:         %v
The passphrase was changed and the entries were exported only once. The other times, except the slowest save, are medians of
several runs.
`, entries, pastVersions, runtime.GOOS, runtime.GOARCH, runtime.NumCPU(),
		round(s.passphraseKey.median), round(s.check.median), checkLimit, round(s.save.median), saveLimit, round(s.save.slowest),
		round(s.flush.average), flushesPerSave, round(s.changePassphrase.median), round(s.export.median), round(s.stopExport))
	for _, found := range s.inDays {
		report += fmt.Sprintf("Questions about %d entries %s (limit %v)\n", entries, found.shape.name, questionLimit)
		for _, q := range found.questions {
			report += fmt.Sprintf("  %-40s %v, slowest %v\n", q.name, round(q.median), round(q.slowest))
		}
		report += "Changes to a tag that all of them have\n"
		for _, c := range found.changes {
			report += fmt.Sprintf("  %-40s %v\n", c.name, round(c.median))
		}
	}
	report += fmt.Sprintf("With %d images and their thumbnails (limits: %v to open, %v to save, %v for a search)\n", images, checkLimit, saveLimit, searchLimit)
	for _, step := range slices.Concat(s.inUse.steps, s.inUse.saves, s.inUse.searches) {
		report += fmt.Sprintf("  %-62s %v, slowest %v\n", step.name, round(step.median), round(step.slowest))
	}
	return report
}

func measure(ctx context.Context, folder string) (found speed, err error) {
	if found, err = measureStorage(ctx, filepath.Join(folder, "storage")); err != nil {
		return found, err
	}
	for i, shape := range shapes {
		answers, err := measureJournal(ctx, filepath.Join(folder, fmt.Sprint("journal", i)), shape)
		if err != nil {
			return found, err
		}
		found.inDays = append(found.inDays, answers)
	}
	found.inUse, err = measureInUse(ctx, filepath.Join(folder, "in use"))
	return found, err
}

func pathsIn(folder string) securestore.Paths {
	return securestore.Paths{Database: filepath.Join(folder, "journal.db"), Attachments: filepath.Join(folder, "attachments")}
}

func create(ctx context.Context, paths securestore.Paths) (*securestore.Store, securestore.Passphrase, securestore.RecoveryKey, error) {
	recoveryKey := securestore.NewRecoveryKey()
	passphrase, err := securestore.NewPassphrase("a passphrase for measuring")
	if err != nil {
		return nil, passphrase, recoveryKey, err
	}
	store, err := securestore.Create(ctx, paths, passphrase, &recoveryKey, journal.ContentVersion, time.Now())
	return store, passphrase, recoveryKey, err
}

func openAndClose(ctx context.Context, paths securestore.Paths, secret securestore.Secret) func() error {
	return func() error {
		opened, err := journal.Open(ctx, paths, secret, time.Now())
		if err != nil {
			return err
		}
		return opened.Close()
	}
}

func measureStorage(ctx context.Context, folder string) (found speed, err error) {
	paths := pathsIn(folder)
	store, passphrase, recoveryKey, err := create(ctx, paths)
	if err != nil {
		return found, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()

	// The journal is still empty, so nearly all of the time goes into making the key.
	if err := repeat(3, task{&found.passphraseKey, openAndClose(ctx, paths, passphrase)}); err != nil {
		return found, err
	}
	ids, err := fill(ctx, store, shapes[0], nil)
	if err != nil {
		return found, err
	}
	// The recovery key avoids the slow step of turning a passphrase into a key.
	if err := repeat(5, task{&found.check, openAndClose(ctx, paths, recoveryKey)}); err != nil {
		return found, err
	}
	save := func() error {
		return store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
			return tx.Put(ids[rand.IntN(entries)], "2026-12-24", shapes[0].entry(nil, nil))
		})
	}
	if err := repeat(100, task{&found.save, save}, task{&found.flush, func() error { return flushNewFile(folder) }}); err != nil {
		return found, err
	}
	if err := repeat(1, task{&found.changePassphrase, func() error { return store.ChangePassphrase(ctx, passphrase, passphrase) }}); err != nil {
		return found, err
	}
	opened, err := journal.Open(ctx, paths, recoveryKey, time.Now())
	if err != nil {
		return found, err
	}
	defer func() { err = errors.Join(err, opened.Close()) }()
	exports := filepath.Join(folder, exportsFolder)
	write := func(ctx context.Context) error {
		_, err := export.Write(ctx, opened, journal.Range{}, exports, time.Now())
		return err
	}
	if err := errors.Join(os.Mkdir(exports, 0o700), repeat(1, task{&found.export, func() error { return write(ctx) }})); err != nil {
		return found, err
	}
	found.stopExport, err = stopHalfway(ctx, exports, write)
	return found, err
}

const exportsFolder = "exports"

// stopHalfway stops an export when it has written the entries of half of the years, and returns how long it then takes to end.
func stopHalfway(ctx context.Context, exports string, write func(context.Context) error) (time.Duration, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	stopped := make(chan time.Time, 1)
	go func() {
		for ; ctx.Err() == nil; time.Sleep(time.Millisecond) {
			if years, _ := filepath.Glob(filepath.Join(exports, "*.tmp", "[0-9]*")); len(years) > shapes[0].days/365/2 {
				stopped <- time.Now()
				stop()
			}
		}
	}()
	if err := write(ctx); !errors.Is(err, context.Canceled) {
		return 0, fmt.Errorf("an export that should be stopped ended with: %w", err)
	}
	return time.Since(<-stopped), nil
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

type named struct {
	name string
	timing
}

type measurements []named

func (m *measurements) add(name string, times int, run func() error) error {
	var taken timing
	err := repeat(times, task{&taken, run})
	*m = append(*m, named{name, taken})
	return err
}

// shape says how the entries of a journal are spread. All of them have the first tag.
type shape struct {
	name      string
	days      int
	moreTags  int // each entry has up to this many
	wordsEach int // on average
}

var shapes = []shape{
	{"over 20 years, with some of 100 tags", 20 * 365, 4, averageWords},
	{"on one day", 1, 4, averageWords},
	{"on one day, with nothing but one tag", 1, 0, 0},
}

// fill returns the identifiers of the entries.
func fill(ctx context.Context, store *securestore.Store, shape shape, attachments []securestore.ID) (ids []securestore.ID, err error) {
	tagIDs := make([]securestore.ID, tags)
	err = store.Update(ctx, time.Now(), func(tx *securestore.Tx) error {
		for i := range tagIDs {
			tagIDs[i] = securestore.NewID()
			if err := tx.Put(tagIDs[i], "tag", fmt.Appendf(nil, `{"kind":"tag","name":"Tag %03d"}`, i)); err != nil {
				return err
			}
		}
		attached := func(i int) []securestore.ID { return attachments[min(i, len(attachments)):min(i+1, len(attachments))] }
		for i := range entries {
			ids = append(ids, securestore.NewID())
			if err := tx.Put(ids[i], "2026-12-24", shape.entry(tagIDs, attached(i))); err != nil {
				return err
			}
		}
		for i := range pastVersions {
			content := fmt.Appendf(nil, `{"kind":"past version","entry":"%s","kept":%q,%s}`, ids[i], time.Now().Format(time.RFC3339), shape.written(tagIDs, attached(i)))
			if err := tx.Put(securestore.NewID(), "past version", content); err != nil {
				return err
			}
		}
		return nil
	})
	return ids, err
}

func (s shape) entry(tagIDs, attachments []securestore.ID) []byte {
	day := lastDay.AddDate(0, 0, -rand.IntN(s.days))
	created := day.Add(time.Duration(rand.IntN(24*60*60)) * time.Second)
	return fmt.Appendf(nil, `{"kind":"entry","date":%q,"created":%q,%s}`, day.Format(time.DateOnly), created.Format(time.RFC3339), s.written(tagIDs, attachments))
}

func (s shape) text() string {
	var text strings.Builder
	for range s.wordsEach/3 + rand.IntN(s.wordsEach*4/3+1) {
		text.WriteString(nextWord())
		text.WriteByte(' ')
	}
	return text.String()
}

func (s shape) written(tagIDs, attachments []securestore.ID) []byte {
	var chosen []securestore.ID
	if tagIDs != nil {
		chosen = append(chosen, tagIDs[0])
		for range rand.IntN(s.moreTags + 1) {
			if id := tagIDs[1+rand.IntN(tags-1)]; !slices.Contains(chosen, id) {
				chosen = append(chosen, id)
			}
		}
	}
	lists, err := json.Marshal(map[string][]securestore.ID{"tags": chosen, "attachments": attachments})
	if err != nil {
		panic(err)
	}
	return fmt.Appendf(nil, `"text":%q,"dialect":"commonmark-0.31.2+strikethrough+tasklist","edited":"2026-12-24T21:15:00-05:00",%s`, s.text(), lists[1:len(lists)-1])
}
