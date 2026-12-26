package journal_test

import (
	"database/sql"
	"errors"
	"testing"
	_ "unsafe" // for go:linkname

	"github.com/papito/deerdairy/internal/securestore"
)

// These are variables of securestore that its own tests replace too.

//go:linkname atStep github.com/papito/deerdairy/internal/securestore.atStep
var atStep func()

//go:linkname commit github.com/papito/deerdairy/internal/securestore.commit
var commit func(*sql.Tx) error

var realCommit = (*sql.Tx).Commit

// doAtStep calls a function once, at a step of the next change on the disk.
func doAtStep(t *testing.T, step int, do func()) {
	t.Helper()
	atStep = func() {
		if step--; step == 0 {
			do()
		}
	}
	t.Cleanup(func() { atStep = func() {} })
}

// failAtTheEnd makes the next save fail at its very end, without saying whether it is in the database. The store cannot find
// out until the returned function is called.
func failAtTheEnd(t *testing.T, paths securestore.Paths, saved bool) (letRead func()) {
	t.Helper()
	var other *sql.DB
	commit = func(tx *sql.Tx) error {
		commit = realCommit
		end := tx.Rollback
		if saved {
			end = tx.Commit
		}
		err := end()
		other, _ = sql.Open("sqlite", paths.Database)
		other.SetMaxOpenConns(1)
		_, lockErr := other.Exec(`BEGIN EXCLUSIVE`)
		if err := errors.Join(err, lockErr); err != nil {
			t.Error(err)
		}
		return errors.New("the disk was gone for a moment")
	}
	return func() {
		commit = realCommit
		if other == nil { // there was no save
			return
		}
		if err := other.Close(); err != nil {
			t.Error(err)
		}
	}
}
