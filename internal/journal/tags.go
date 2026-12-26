package journal

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/papito/deerdairy/internal/securestore"
)

// Look is what the writer chooses for a tag. The color and the emoji can be empty.
type Look struct {
	Name  string `json:"name"`
	Color string `json:"color,omitzero"`
	Emoji string `json:"emoji,omitzero"`
}

var colors = []string{"red", "orange", "yellow", "lime", "green", "teal", "sky", "blue", "indigo", "purple", "pink", "brown"}

const (
	maxNameCharacters = 50
	maxNameBytes      = 2000 // one character can be made of any number of code points
	maxEmojiBytes     = 100
)

var (
	ErrTagNameUnusable = errors.New("a tag cannot have this name")
	ErrTagNameTooLong  = errors.New("the name of the tag is too long")
	ErrNoSuchColor     = errors.New("this color is not offered")
	ErrNotAnEmoji      = errors.New("this is not one emoji")
)

// TagNameTakenError has the tag that already has the name, so that the page can offer to merge the two.
type TagNameTakenError struct{ Tag securestore.ID }

func (*TagNameTakenError) Error() string { return "another tag has this name" }

func tagName(typed string) (string, error) {
	name := strings.TrimSpace(typed)
	isVisible := func(r rune) bool { return unicode.IsGraphic(r) && !unicode.IsSpace(r) }
	isControl := func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp) }
	switch {
	case !utf8.ValidString(name) || !strings.ContainsFunc(name, isVisible) || strings.ContainsFunc(name, isControl):
		return "", ErrTagNameUnusable
	case len(name) > maxNameBytes || uniseg.GraphemeClusterCount(name) > maxNameCharacters:
		return "", ErrTagNameTooLong
	}
	return name, nil
}

var flagOrKey = regexp.MustCompile(`^([\x{1F1E6}-\x{1F1FF}]{2}|[0-9#*]\x{FE0F}?\x{20E3})$`)

func isEmoji(text string) bool {
	if len(text) > maxEmojiBytes || uniseg.GraphemeClusterCount(text) != 1 {
		return false
	}
	first, _ := utf8.DecodeRuneInString(text)
	// Only a pictograph forms one character with another pictograph that is joined to it. This also works for future emojis,
	// because Unicode has reserved code points for them.
	return flagOrKey.MatchString(text) || uniseg.GraphemeClusterCount(string(first)+"\u200d🦌") == 1
}

// nameKey is the same for names that differ only in capitals or in how their accents are encoded.
func nameKey(name string) string { return norm.NFC.String(cases.Fold().String(norm.NFC.String(name))) }

// tagNamed ignores deleted tags.
func (v *view) tagNamed(key string) *tag {
	for _, t := range v.tags {
		if !t.isDeleted() && t.key == key {
			return t
		}
	}
	return nil
}

type Tag struct {
	ID securestore.ID `json:"id"`
	Look
	Entries int `json:"entries"` // that have it, without those in Recently deleted
	// WithNothingElse counts the entries that go to Recently deleted together with the tag.
	WithNothingElse int `json:"withNothingElse"`
}

// DeletedTag is a tag in Recently deleted.
type DeletedTag struct {
	ID securestore.ID `json:"id"`
	Look
	Deleted time.Time `json:"deleted"`
	Until   time.Time `json:"until"`   // it can be restored at least until then
	Entries int       `json:"entries"` // that have the tag again once it is restored
	// Returning counts those of the Entries that come back from Recently deleted with the tag.
	Returning int `json:"returning"`
	// ReplacedBy is the tag that has the same name now. Restoring the deleted tag puts this one in its place.
	ReplacedBy securestore.ID `json:"replacedBy,omitzero"`
	// These are deleted for good together with the tag.
	EntriesGone      int `json:"entriesGone"`
	PastVersionsGone int `json:"pastVersionsGone"`
}

type Tags struct {
	Tags    []Tag        `json:"tags"`    // sorted by name
	Deleted []DeletedTag `json:"deleted"` // the latest first
}

func (j *Journal) Tags() (none securestore.Hidden[Tags], _ error) {
	if err := j.begin(); err != nil {
		return none, err
	}
	defer j.mu.Unlock()
	live, deleted := make(map[securestore.ID]*Tag), make(map[securestore.ID]*DeletedTag)
	for id, t := range j.tags {
		if !t.isDeleted() {
			live[id] = &Tag{ID: id, Look: t.Look}
			continue
		}
		deleted[id] = &DeletedTag{ID: id, Look: t.Look, Deleted: t.Deleted, Until: t.Deleted.Add(KeepFor)}
		if other := j.tagNamed(t.key); other != nil {
			deleted[id].ReplacedBy = other.id
		}
	}
	goneWith := make(map[securestore.ID]*DeletedTag) // entries that are deleted for good with a tag
	for id, e := range j.entries {
		visible := 0
		var last *Tag
		for _, tagID := range e.Tags {
			if t := live[tagID]; t != nil && !e.isDeleted() {
				t.Entries++
				visible, last = visible+1, t
			} else if t := deleted[tagID]; t != nil {
				if !e.isDeleted() || e.DeletedWithTag {
					t.Entries++
				}
				if e.DeletedWithTag {
					t.Returning++
				}
				if e.isDeleted() && e.bare && len(e.Tags) == 1 {
					t.EntriesGone++
					goneWith[id] = t
				}
			}
		}
		if e.bare && visible == 1 {
			last.WithNothingElse++
		}
	}
	for _, p := range j.pastVersions {
		t := goneWith[p.Entry]
		if t == nil && p.bare && len(p.Tags) == 1 {
			t = deleted[p.Tags[0]]
		}
		if t != nil {
			t.PastVersionsGone++
		}
	}

	found := Tags{Tags: []Tag{}, Deleted: []DeletedTag{}}
	for _, t := range live {
		found.Tags = append(found.Tags, *t)
	}
	for _, t := range deleted {
		found.Deleted = append(found.Deleted, *t)
	}
	slices.SortFunc(found.Tags, func(a, b Tag) int { return cmp.Compare(nameKey(a.Name), nameKey(b.Name)) })
	slices.SortFunc(found.Deleted, func(a, b DeletedTag) int {
		return cmp.Or(b.Deleted.Compare(a.Deleted), bytes.Compare(a.ID[:], b.ID[:]))
	})
	return securestore.Hide(found), nil
}

// TagChange is a new look for a tag. What is nil stays as it is.
type TagChange struct {
	ID    securestore.ID              `json:"id"`
	Name  securestore.Hidden[*string] `json:"name"`
	Color securestore.Hidden[*string] `json:"color"`
	Emoji securestore.Hidden[*string] `json:"emoji"`
}

// ChangeTag returns a TagNameTakenError if another tag has the name, and securestore.ErrNotFound if the tag is gone or in
// Recently deleted. It does not count as editing the entries that have the tag, and neither do the other changes to tags below.
func (j *Journal) ChangeTag(ctx context.Context, change TagChange, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	if !j.isVisible(change.ID) {
		return securestore.ErrNotFound
	}
	changed := j.tags[change.ID].tagRecord
	if name := change.Name.Reveal(); name != nil {
		var err error
		if changed.Name, err = tagName(*name); err != nil {
			return err
		}
		if other := j.tagNamed(nameKey(changed.Name)); other != nil && other.id != change.ID {
			return &TagNameTakenError{other.id}
		}
	}
	if color := change.Color.Reveal(); color != nil {
		if changed.Color = *color; *color != "" && !slices.Contains(colors, *color) {
			return ErrNoSuchColor
		}
	}
	if emoji := change.Emoji.Reveal(); emoji != nil {
		if changed.Emoji = strings.TrimSpace(*emoji); changed.Emoji != "" && !isEmoji(changed.Emoji) {
			return ErrNotAnEmoji
		}
	}
	if changed.Look == j.tags[change.ID].Look {
		return nil
	}
	return j.update(ctx, now, func(tx *transaction) error { return tx.putTag(change.ID, changed) })
}

// MergeTags adds one tag to everything that has the other, and moves the other to Recently deleted if it is not already there.
func (j *Journal) MergeTags(ctx context.Context, id, into securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	if j.tags[id] == nil || !j.isVisible(into) || id == into {
		return securestore.ErrNotFound
	}
	return j.update(ctx, now, func(tx *transaction) error {
		if err := tx.replaceTag(id, into, id); err != nil || j.tags[id].isDeleted() {
			return err
		}
		merged := j.tags[id].tagRecord
		merged.Deleted = now.UTC()
		return tx.putTag(id, merged)
	})
}

// DeleteTag moves a tag to Recently deleted, together with the entries that have nothing else. It does nothing if the tag is
// already there.
func (j *Journal) DeleteTag(ctx context.Context, id securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	if j.tags[id] == nil {
		return securestore.ErrNotFound
	} else if j.tags[id].isDeleted() {
		return nil
	}
	return j.update(ctx, now, func(tx *transaction) error {
		for _, e := range slices.Backward(j.live) { // removing the last ones first is much faster
			if !e.bare || !slices.Contains(e.Tags, id) || len(j.visible(e.Tags)) > 1 {
				continue
			}
			found, err := tx.entry(e.id)
			if err != nil {
				return err
			}
			found.Deleted, found.DeletedWithTag = now.UTC(), true
			if err := tx.putEntry(e.id, e.revision, found); err != nil {
				return err
			}
		}
		deleted := j.tags[id].tagRecord
		deleted.Deleted = now.UTC()
		return tx.putTag(id, deleted)
	})
}

// RestoreTag brings a tag back from Recently deleted, together with the entries that went there because of it. If another tag has
// its name now, that tag takes its place, and the old one is deleted for good.
func (j *Journal) RestoreTag(ctx context.Context, id securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	t := j.tags[id]
	if t == nil {
		return securestore.ErrNotFound
	} else if !t.isDeleted() {
		return nil
	}
	return j.update(ctx, now, func(tx *transaction) error { return tx.restoreTag(t) })
}

// restoreNeededTag must come before anything else in a save, because it uses the journal as it was before the save.
func (tx *transaction) restoreNeededTag(bare bool, tags []securestore.ID) error {
	if needed := tx.journal.neededTag(bare, tags); needed != nil {
		return tx.restoreTag(needed)
	}
	return nil
}

func (tx *transaction) restoreTag(t *tag) error {
	if other := tx.journal.tagNamed(t.key); other != nil {
		if err := tx.replaceTag(t.id, other.id); err != nil {
			return err
		}
		return tx.deleteTag(t.id)
	}
	if err := tx.replaceTag(t.id, t.id); err != nil {
		return err
	}
	restored := t.tagRecord
	restored.Deleted = time.Time{}
	return tx.putTag(t.id, restored)
}

// DeleteTagForGood deletes a tag that is in Recently deleted, and the deleted entries and past versions that have nothing else. If
// the tag was restored meanwhile, it returns securestore.ErrNotFound.
func (j *Journal) DeleteTagForGood(ctx context.Context, id securestore.ID, now time.Time) error {
	if err := j.begin(); err != nil {
		return err
	}
	defer j.mu.Unlock()
	if j.tags[id] == nil {
		return nil // this can be a repeated request
	} else if j.isVisible(id) {
		return securestore.ErrNotFound
	}
	return j.update(ctx, now, func(tx *transaction) error { return tx.deleteTagForGood(id) })
}

func (tx *transaction) deleteTagForGood(id securestore.ID) error {
	if err := tx.replaceTag(id); err != nil {
		return err
	}
	return tx.deleteTag(id)
}

// replaceTag replaces a tag with others, which must be visible once this save is finished and can include the tag itself.
// Entries that were deleted with their last tag are then restored. If there are no others, everything in Recently deleted and
// in past versions that has nothing left is deleted for good.
func (tx *transaction) replaceTag(id securestore.ID, by ...securestore.ID) error {
	gone := make(map[securestore.ID]bool)
	for _, e := range slices.SortedFunc(maps.Values(tx.journal.entries), compareEntries) {
		returns := e.DeletedWithTag && len(by) > 0
		if !slices.Contains(e.Tags, id) || !returns && slices.Equal(replaced(e.Tags, id, by), e.Tags) {
			continue
		}
		found, err := tx.entry(e.id)
		if errors.Is(err, securestore.ErrNotFound) {
			continue // it was deleted earlier in this save
		} else if err != nil {
			return err
		}
		if found.Tags = replaced(found.Tags, id, by); returns {
			found.Deleted, found.DeletedWithTag = time.Time{}, false
		}
		if e.isDeleted() && e.bare && len(found.Tags) == 0 {
			gone[e.id] = true
			err = tx.deleteEntry(e.id)
		} else {
			err = tx.putEntry(e.id, e.revision, found)
		}
		if err != nil {
			return err
		}
	}
	for _, p := range tx.journal.pastVersions {
		if !gone[p.Entry] && (!slices.Contains(p.Tags, id) || slices.Equal(replaced(p.Tags, id, by), p.Tags)) {
			continue
		}
		found, err := tx.pastVersion(p.id)
		if errors.Is(err, securestore.ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		if found.Tags = replaced(found.Tags, id, by); gone[p.Entry] || p.bare && len(found.Tags) == 0 {
			err = tx.deletePastVersion(p.id)
		} else {
			err = tx.putPastVersion(p.id, found)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func replaced(tags []securestore.ID, id securestore.ID, by []securestore.ID) (changed []securestore.ID) {
	for _, tag := range tags {
		if tag != id {
			changed = append(changed, tag)
			continue
		}
		for _, other := range by {
			if other == id || !slices.Contains(tags, other) {
				changed = append(changed, other)
			}
		}
	}
	return changed
}

// isLastOf reports whether something would be empty without this tag, after the changes made so far in this save.
func (tx *transaction) isLastOf(id securestore.ID) (bool, error) {
	last := func(w written, err error) (bool, error) {
		if errors.Is(err, securestore.ErrNotFound) {
			return false, nil
		}
		return err == nil && len(w.Tags) == 1, err
	}
	for _, e := range tx.journal.entries {
		if e.bare && slices.Contains(e.Tags, id) {
			found, err := tx.entry(e.id)
			if isLast, err := last(found.written, err); isLast || err != nil {
				return isLast, err
			}
		}
	}
	for _, p := range tx.journal.pastVersions {
		if p.bare && slices.Contains(p.Tags, id) {
			found, err := tx.pastVersion(p.id)
			if isLast, err := last(found.written, err); isLast || err != nil {
				return isLast, err
			}
		}
	}
	return false, nil
}
