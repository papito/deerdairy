package journal

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/papito/deerdairy/internal/securestore"
)

const MaxAttachment = 500 << 20 // bytes

const maxFileName = 1024 // bytes. No system allows longer names

var (
	ErrAttachmentTooLarge = errors.New("the file is too large to be attached")
	ErrFileNameUnusable   = errors.New("an attachment cannot have this name")
)

// Attachment describes an attachment. Methods return it hidden, because it is content.
type Attachment struct {
	ID   securestore.ID `json:"id"`
	Name string         `json:"name"`
	Type string         `json:"type"`
	Size int64          `json:"size"`
	// Damaged means that the file cannot be read. If its record is damaged too, or a repair has deleted it, only the ID is known.
	Damaged bool `json:"damaged,omitzero"`
	// Image tells whether the file can be shown: see [IsImage].
	Image bool `json:"image,omitzero"`
	// Thumbnail tells whether OpenThumbnail finds one.
	Thumbnail bool `json:"thumbnail,omitzero"`
}

func (j *Journal) learnAttachments() error {
	damaged := make(map[securestore.ID]bool)
	for _, d := range j.store.ReplaceableDamage() {
		damaged[d.ID] = true
		j.learnThumbnail(d.Description(), thumbnail{d.ID, true})
	}
	for file, err := range j.store.Files() {
		if err != nil {
			return err
		}
		if file.Replaceable() && !damaged[file.ID()] {
			j.learnThumbnail(file.Description(), thumbnail{file.ID(), false})
		} else if !file.Replaceable() {
			j.attachments[file.ID()] = &Attachment{ID: file.ID(), Name: file.Name(), Type: file.Type(), Size: file.Size(), Image: IsImage(file.Type())}
		}
	}
	j.learnDamage()
	return nil
}

func (j *Journal) learnDamage() {
	damaged := make(map[securestore.ID]bool)
	for _, d := range j.store.Damage() {
		damaged[d.ID] = true
	}
	for id, a := range j.attachments {
		a.Damaged = damaged[id]
	}
}

func (v *view) describeAttachments(ids []securestore.ID) []Attachment {
	found := make([]Attachment, 0, len(ids))
	for _, id := range ids {
		if a := v.attachments[id]; a != nil {
			described := *a
			_, described.Thumbnail = v.usableThumbnail(id)
			found = append(found, described)
		} else {
			found = append(found, Attachment{ID: id, Damaged: true})
		}
	}
	return found
}

// AddAttachment encrypts a file while reading it, and adds it to the journal: see [securestore.Store.WriteFile]. The journal can be
// used meanwhile. After that, Save can add the attachment to any number of entries. This does not count as a change by the writer.
//
// The type of an image comes from its content. Any other file gets the claimed type, unless that is one of an image: see [IsImage].
func (j *Journal) AddAttachment(ctx context.Context, name, claimedType string, size int64, content io.Reader) (none securestore.Hidden[Attachment], _ error) {
	if size > MaxAttachment {
		return none, ErrAttachmentTooLarge
	}
	if name == "" || len(name) > maxFileName || !utf8.ValidString(name) {
		return none, ErrFileNameUnusable
	}
	if j.Damage() != (Damage{}) {
		return none, securestore.ErrDamaged
	}
	buffered := bufio.NewReaderSize(content, startSize)
	start, _ := buffered.Peek(startSize) // a file can be shorter. After any other error, WriteFile fails too
	added := Attachment{ID: securestore.NewID(), Name: name, Type: typeOf(claimedType, start), Size: size}
	added.Image = IsImage(added.Type)
	if err := j.addFile(ctx, added.ID, name, added.Type, size, buffered, func(tx *transaction, file *securestore.NewFile) error {
		tx.note(added.ID, false, func() { j.attachments[added.ID], j.unsaved[added.ID] = &added, true })
		return tx.PutFile(file, name)
	}); err != nil {
		return none, err
	}
	return securestore.Hide(added), nil
}

// addFile encrypts a file, and then calls put in a transaction that does not count as a change by the writer.
func (j *Journal) addFile(ctx context.Context, id securestore.ID, name, mediaType string, size int64, content io.Reader, put func(*transaction, *securestore.NewFile) error) error {
	file, err := j.store.WriteFile(ctx, id, name, mediaType, size, content)
	if err != nil {
		return err
	}
	defer file.Discard()
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	return j.update(ctx, time.Time{}, func(tx *transaction) error { return put(tx, file) })
}

// OpenAttachment opens an attachment for reading: see [securestore.Store.OpenFile].
func (j *Journal) OpenAttachment(id securestore.ID) (*securestore.FileReader, error) {
	if err := j.begin(); err != nil {
		return nil, err
	}
	defer j.mu.Unlock()
	if j.attachments[id] == nil {
		return nil, securestore.ErrNotFound
	}
	return j.store.OpenFile(id)
}

// RemoveUnusedAttachments deletes for good the attachments that no entry or past version uses, the thumbnails whose original is gone,
// and the files that interrupted changes have left. It keeps attachments that were added since Open and have not been in an entry yet.
// It does nothing while the journal is damaged.
func (j *Journal) RemoveUnusedAttachments(ctx context.Context) error {
	if j.Damage() != (Damage{}) {
		return nil
	}
	removed, err := j.removeUnusedAttachments(ctx)
	if err == nil {
		err = j.store.RemoveUnusedFiles(ctx)
	}
	if err != nil {
		slog.Error("could not remove unused attachments", "error", err)
	} else if removed > 0 {
		slog.Debug("removed unused attachments", "attachments", removed)
	}
	return err
}

func (j *Journal) removeUnusedAttachments(ctx context.Context) (removed int, _ error) {
	if err := j.begin(); err != nil {
		return 0, err
	}
	defer j.mu.Unlock()
	used := make(map[securestore.ID]bool)
	for _, e := range j.entries {
		for _, id := range e.Attachments {
			used[id] = true
		}
	}
	for _, p := range j.pastVersions {
		for _, id := range p.Attachments {
			used[id] = true
		}
	}
	kept := make(map[securestore.ID]bool)
	err := j.update(ctx, time.Time{}, func(tx *transaction) error {
		for id := range j.attachments {
			if used[id] || j.unsaved[id] || slices.ContainsFunc(j.notUnderstood, func(content string) bool { return strings.Contains(content, id.String()) }) {
				kept[id] = true
				continue
			}
			removed++
			if err := tx.delete(id, func() { delete(j.attachments, id) }); err != nil {
				return err
			}
		}
		for original := range j.thumbnails {
			if kept[original] {
				continue
			}
			if err := tx.deleteThumbnails(original); err != nil {
				return err
			}
		}
		return nil
	})
	return removed, err
}

func (j *Journal) noteSaved(ids []securestore.ID) {
	for _, id := range ids {
		delete(j.unsaved, id)
	}
}
