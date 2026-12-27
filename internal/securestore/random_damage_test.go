package securestore

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

const pageSize = 32768

// A failing disk can damage any part of the file, and not only what a query can reach.
func TestDamageAnywhereInTheFileIsNoticedAndCanBeRepaired(t *testing.T) {
	times := 80
	if testing.Short() {
		times = 8
	}
	paths := newJournal(t)
	store := openJournal(t, paths, sampleKey)
	var states []map[ID]string
	var files [][]byte
	for number := range 4 {
		if err := store.Update(t.Context(), testTime.Add(time.Duration(number)*time.Hour), func(tx *Tx) error {
			for i := range 40 {
				id := ID{byte(i % 20), byte(i), 1}
				if i%4 >= number { // each quarter of the records is last changed by another save
					if err := tx.Put(id, fmt.Sprint("saved ", number), quoted(strings.Repeat(fmt.Sprint(number, i, " "), i*i))); err != nil {
						return err
					}
				}
			}
			if number > 0 {
				if err := tx.Delete(ID{100, byte(number - 1)}); err != nil {
					return err
				}
			}
			return tx.Put(ID{100, byte(number)}, "a text", quoted(strings.Repeat("long ", 10_000)))
		}); err != nil {
			t.Fatal(err)
		}
		states = append(states, everything(t, store))
		files = append(files, readFile(t, paths.Database))
	}
	closeStore(t, store)
	current := files[len(files)-1]

	anywhere := func() int { return rand.IntN(len(current)) }
	damage := []func(database []byte) string{
		func(database []byte) string {
			position, bit := anywhere(), rand.IntN(8)
			database[position] ^= 1 << bit
			return fmt.Sprintf("bit %d of byte %d", bit, position)
		},
		func(database []byte) string {
			// SQLite's own data is at the start of each page, and that of the whole file is at the start of the first.
			position, bit := anywhere()/pageSize*pageSize*rand.IntN(2)+rand.IntN(120), rand.IntN(8)
			database[position] ^= 1 << bit
			return fmt.Sprintf("bit %d of byte %d", bit, position)
		},
		func(database []byte) string {
			size := []int{512, blockSize}[rand.IntN(2)]
			start := anywhere() / size * size
			clear(database[start : start+size])
			return fmt.Sprintf("%d bytes at %d erased", size, start)
		},
		func(database []byte) string {
			number := rand.IntN(len(files) - 1)
			start := rand.IntN(min(len(files[number]), len(database))/pageSize) * pageSize
			copy(database[start:start+pageSize], files[number][start:])
			return fmt.Sprintf("the page at %d as it was after save %d", start, number)
		},
	}
	for i := range times {
		database := bytes.Clone(current)
		t.Run(damage[i%len(damage)](database), func(t *testing.T) {
			t.Parallel()
			paths := journalFrom(t, database)
			store, err := Open(t.Context(), paths, sampleKey, newestVersion)
			if errors.Is(err, ErrUnreadable) && !bytes.Equal(database[:pageSize], current[:pageSize]) {
				return
			} else if err != nil {
				t.Fatal(err)
			}
			checkReadable(t, store, states...)
			closeStore(t, store)
			checkRepairs(t, paths)
		})
	}
}
