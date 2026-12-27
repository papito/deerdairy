package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/papito/deerdairy/internal/journal"
	"github.com/papito/deerdairy/internal/securestore"
)

var (
	// ErrListUnusable means that nobody knows which files the backups use, because a list is missing or damaged, or because a sync service
	// has not downloaded a backup or its list.
	ErrListUnusable = errors.New("the list of a backup's files is missing or damaged")
	// ErrCopyUnusable means that the backups have a damaged copy of an attachment, or none, and that it could not be copied again.
	ErrCopyUnusable = errors.New("an attachment in the backups is damaged or missing")
	// ErrAttachmentsUnreadable means that nobody knows whether an attachment in the backups is intact, for example because the drive has
	// a defect or a sync service has not downloaded it.
	ErrAttachmentsUnreadable = errors.New("an attachment in the backups cannot be read")
	// ErrAttachmentsGone means that not even the names of the attachments in the backups can be read anymore.
	ErrAttachmentsGone = errors.New("the folder with the attachments of the backups cannot be read")
)

const (
	listLayout = "2006-01-02T15-04-05Z.files"
	// unfinishedLimit is how long another computer or a sync service can need to complete a backup in the same folder.
	unfinishedLimit = 7 * 24 * time.Hour
)

// renamed matches the names of backups and lists that have an extra ending. Some sync services do this to a file whose content is only
// online. For example, iCloud Drive did it before macOS 14.
var renamed = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d-\d\d-\d\dZ\.(db|files)\.`)

func (b Backup) list() string { return filepath.Join(b.folder(), b.Made.Format(listLayout)) }

// encodeList returns the names in a fixed order and form, so that a list with any damage differs from it.
func encodeList(names []securestore.ID) []byte {
	lines := make([]string, len(names))
	for i, name := range names {
		lines[i] = name.String() + "\n"
	}
	slices.Sort(lines)
	text := strings.Join(lines, "")
	return fmt.Appendf(nil, "%ssha256 %x\n", text, sha256.Sum256([]byte(text)))
}

func readList(path string) (names []securestore.ID, err error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, securestore.ExplainFileError(err)
	}
	for line := range strings.Lines(string(content)) {
		if name, err := securestore.ParseID(strings.TrimSuffix(line, "\n")); err == nil {
			names = append(names, name)
		}
	}
	if !bytes.Equal(encodeList(names), content) {
		return nil, ErrListUnusable
	}
	return names, nil
}

// deleteUnused deletes the files that no backup in the folder of a journal uses. It deletes nothing unless it can read the lists of
// all backups. It keeps what was added after the given time, unless that is zero.
func deleteUnused(ctx context.Context, folder string, addedUntil time.Time) error {
	attachments := filepath.Join(folder, attachmentsFolder)
	// This comes before reading the lists, so that a file whose list appears in between is not deleted.
	files, err := os.ReadDir(attachments)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return securestore.ExplainFileError(err)
	}
	used, err := usedFiles(folder, addedUntil)
	if err != nil {
		return err
	}
	var failed error
	for _, file := range files {
		if ctx.Err() != nil {
			return errors.Join(failed, ctx.Err())
		}
		text, isTemporary := strings.CutSuffix(file.Name(), temporarySuffix)
		name, err := securestore.ParseID(text)
		if err != nil || !file.Type().IsRegular() || !isTemporary && used[name] {
			continue
		}
		path := filepath.Join(attachments, file.Name())
		if !addedUntil.IsZero() {
			if info, err := os.Lstat(path); err != nil || info.ModTime().After(addedUntil) {
				continue
			}
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = errors.Join(failed, securestore.ExplainFileError(err))
		}
		atStep()
	}
	return failed
}

// usedFiles also deletes the lists whose backup is gone.
func usedFiles(folder string, addedUntil time.Time) (map[securestore.ID]bool, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, securestore.ExplainFileError(err)
	}
	backups, lists := make(map[time.Time]bool), make(map[time.Time]bool)
	for _, entry := range entries {
		if renamed.MatchString(entry.Name()) && !strings.HasSuffix(entry.Name(), temporarySuffix) {
			return nil, ErrListUnusable
		}
		if made, ok := parseName(nameLayout, entry); ok {
			backups[made] = true
		} else if made, ok := parseName(listLayout, entry); ok {
			lists[made] = true
		}
	}
	for made := range backups {
		if !lists[made] {
			return nil, ErrListUnusable
		}
	}
	used := make(map[securestore.ID]bool)
	for made := range lists {
		path := filepath.Join(folder, made.Format(listLayout))
		if !backups[made] && (addedUntil.IsZero() || !made.After(addedUntil)) {
			if err := os.Remove(path); err != nil {
				return nil, securestore.ExplainFileError(err)
			}
			atStep()
			continue
		}
		names, err := readList(path)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			used[name] = true
		}
	}
	return used, nil
}

func parseName(layout string, entry fs.DirEntry) (made time.Time, ok bool) {
	made, err := time.Parse(layout, entry.Name())
	return made, err == nil && entry.Type().IsRegular() && made.Format(layout) == entry.Name()
}

// WithAttachments returns the roots whose copies of a journal's attachments can be read now.
func WithAttachments(id securestore.ID, roots ...string) (found []string) {
	roots, err := rootsWith(id, roots)
	for _, root := range roots {
		if _, readErr := os.ReadDir(Backup{Journal: id, root: root}.Paths().Attachments); readErr != nil {
			err = errors.Join(err, securestore.ExplainFileError(readErr))
			continue
		}
		found = append(found, root)
	}
	if err != nil {
		slog.Info("could not look for attachments in all backup folders", "error", err)
	}
	return found
}

// RecoverAttachments brings back the damaged and missing attachments of a journal for which some root has an intact copy. If others are
// left, and some root may have a copy that cannot be read, it returns ErrAttachmentsUnreadable or ErrAttachmentsGone.
func RecoverAttachments(ctx context.Context, j *journal.Journal, roots ...string) error {
	var unreadable error
	for _, root := range roots {
		recovered, err := j.RecoverAttachments(ctx, Backup{Journal: j.ID(), root: root}.Paths().Attachments)
		if errors.Is(err, securestore.ErrFileUnreadable) {
			unreadable = errors.Join(unreadable, err)
		} else if err != nil {
			return err
		}
		slog.Info("looked for damaged attachments in the backups", "recovered", recovered)
	}
	if len(j.DamagedAttachments()) == 0 {
		return nil
	}
	return explainUnreadable(unreadable)
}

// CheckCopies reads the copies of the journal's attachments in a root completely, and copies those again that are damaged or missing.
// It starts after the given identifier. After each copy, it calls checked with whether the journal's own file turned out to be
// damaged. It returns ErrMissing if there are no copies yet.
func CheckCopies(ctx context.Context, j *journal.Journal, root string, after securestore.ID, checked func(id securestore.ID, damaged bool)) error {
	folder := Backup{Journal: j.ID(), root: root}.Paths().Attachments
	if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
		return ErrMissing
	}
	return j.CheckCopies(ctx, folder, after, func(id securestore.ID, problem securestore.Problem) error {
		var err error
		if problem != "" {
			err = copyAgain(ctx, j, id, folder)
		}
		if err != nil && !errors.Is(err, securestore.ErrDamaged) {
			return err
		}
		checked(id, err != nil)
		return nil
	})
}

// copyAgain waits for a backup that is being made. Otherwise, it could bring back a file that a deletion of older backups has just
// deleted.
func copyAgain(ctx context.Context, j *journal.Journal, id securestore.ID, folder string) error {
	if err := beginMaking(ctx); err != nil {
		return err
	}
	defer endMaking()
	err := j.CopyAgain(ctx, id, folder)
	if err == nil {
		slog.Info("replaced a damaged or missing copy of a file in the backups")
	} else if ctx.Err() == nil && !errors.Is(err, securestore.ErrDamaged) {
		err = fmt.Errorf("%w: %w", ErrCopyUnusable, err)
	}
	return err
}
