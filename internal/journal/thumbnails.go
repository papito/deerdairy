package journal

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/papito/deerdairy/internal/securestore"
)

const MaxThumbnail = 1 << 20 // bytes

var ErrNotAThumbnail = errors.New("this cannot be a thumbnail")

type thumbnail struct {
	id      securestore.ID
	damaged bool
}

// learnThumbnail keeps a file whose description is not an identifier under ID{}, so that it is removed like a thumbnail whose
// original is gone.
func (v *view) learnThumbnail(description string, t thumbnail) {
	original, _ := securestore.ParseID(description)
	v.thumbnails[original] = append(v.thumbnails[original], t)
}

func (v *view) usableThumbnail(original securestore.ID) (id securestore.ID, found bool) {
	i := slices.IndexFunc(v.thumbnails[original], func(t thumbnail) bool { return !t.damaged })
	if i < 0 {
		return id, false
	}
	return v.thumbnails[original][i].id, true
}

// AddThumbnail stores a small JPEG or PNG version of an image in the journal, and replaces the one that the image had. This does not
// count as a change by the writer. It returns securestore.ErrNotFound if there is no such image.
func (j *Journal) AddThumbnail(ctx context.Context, original securestore.ID, content []byte) error {
	mediaType := imageType(content[:min(len(content), startSize)])
	if len(content) > MaxThumbnail || mediaType != "image/jpeg" && mediaType != "image/png" {
		return ErrNotAThumbnail
	}
	if j.Damage() != (Damage{}) {
		return securestore.ErrDamaged
	}
	if err := j.checkImage(original); err != nil {
		return err
	}
	added := thumbnail{id: securestore.NewID()}
	return j.addFile(ctx, added.id, "", mediaType, int64(len(content)), bytes.NewReader(content), func(tx *transaction, file *securestore.NewFile) error {
		if err := tx.deleteThumbnails(original); err != nil {
			return err
		}
		tx.note(added.id, false, func() { j.thumbnails[original] = []thumbnail{added} })
		return tx.PutReplaceableFile(file, original.String())
	})
}

func (j *Journal) checkImage(id securestore.ID) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	if a := j.attachments[id]; a == nil || !a.Image {
		return securestore.ErrNotFound
	}
	return nil
}

// OpenThumbnail opens the thumbnail of an image: see [securestore.Store.OpenFile].
func (j *Journal) OpenThumbnail(original securestore.ID) (*securestore.FileReader, error) {
	if err := j.begin(); err != nil {
		return nil, err
	}
	defer j.mu.Unlock()
	id, found := j.usableThumbnail(original)
	if !found {
		return nil, securestore.ErrNotFound
	}
	return j.store.OpenFile(id)
}

func (tx *transaction) deleteThumbnails(original securestore.ID) error {
	for _, t := range tx.journal.thumbnails[original] {
		if err := tx.delete(t.id, func() { delete(tx.journal.thumbnails, original) }); err != nil {
			return err
		}
	}
	return nil
}
