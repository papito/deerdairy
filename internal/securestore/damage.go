package securestore

import (
	"context"
	"log/slog"
	"slices"
)

// Damage is one thing that is wrong with a journal. It prints as "[hidden]".
type Damage struct {
	Part    Part
	Problem Problem
	ID      ID // only for a record or file
	hidden[string]
}

// Description is the one the record was saved with. It is empty if it is unknown.
func (d Damage) Description() string { return d.value() }

type Part string

const (
	PartRecord Part = "record"
	// PartFile means that the file or its record is damaged.
	PartFile Part = "file"
	// PartReplaceableFile is a file that was saved with PutReplaceableFile. Store.Damage never lists it.
	PartReplaceableFile Part = "replaceable file"
	// PartOlderKeys is the record with the keys of older copies. A repair can only delete it. The copies then open only
	// with their own passphrase or recovery key.
	PartOlderKeys Part = "older keys"
	// PartSummary means that records can be missing or older without being listed as damage. A repair does not
	// change that, although the protected summary is then intact again.
	PartSummary Part = "protected summary"
	PartKeySlot Part = "key slot"
	// PartDatabase means that the structure of the database file is broken, for example because the disk lost a part of
	// it. What can still be read is as reliable as with any other damage: the protected summary shows if a record is
	// missing or older, unless PartSummary is listed too. A repair writes everything to a new file and replaces the old
	// one.
	PartDatabase Part = "database"
	// PartStray is something in the database that is not part of a journal. Every repair removes it.
	PartStray Part = "stray row"
)

type Problem string

const (
	Changed    Problem = "changed"
	Missing    Problem = "missing"
	Older      Problem = "older"      // replaced with an older version
	Unexpected Problem = "unexpected" // for example a deleted record that was put back
	Unreadable Problem = "unreadable" // the disk fails to read a part of the database or of a file. For files, only CheckFiles finds this
)

func logDamage(damage []Damage) {
	counts := make(map[Part]int)
	for _, d := range damage {
		counts[d.Part]++
	}
	slog.Info("found damage", "records", counts[PartRecord], "files", counts[PartFile],
		"replaceable files", counts[PartReplaceableFile], "summary", counts[PartSummary],
		"key slots", counts[PartKeySlot], "stray rows", counts[PartStray], "older keys", counts[PartOlderKeys],
		"database", counts[PartDatabase])
}

func (s *summary) report(part Part, problem Problem) {
	if !slices.ContainsFunc(s.damage, func(d Damage) bool { return d.Part == part && d.Problem == problem }) {
		s.damage = append(s.damage, Damage{part, problem, ID{}, hide("")})
	}
}

func (i item) damage(problem Problem) Damage {
	return Damage{i.Type.part(), problem, i.ID, hide(i.Description)}
}

// lostSaves is added to the highest known version if the last one is unknown, so that the next version is higher than
// all lost ones. It is enough for 65,536 lost saves.
const lostSaves = longestStep << 16

// check reads the whole journal and compares it with its protected summary. It returns the summary as a repair
// would save it, together with the damage. It returns nil if nothing can be decrypted with these keys.
//
// What can be decrypted is genuine, but can be older than the rest. The versions show what is.
func check(ctx context.Context, db querier, folder string, recordKey, summaryKey key) (*summary, error) {
	s := &summary{damaged: make(map[ID]Damage), damagedFiles: make(map[ID]Damage)}
	var err error
	if s.sealed, err = sealedTop(ctx, db); err != nil {
		return nil, err
	}
	for _, sealed := range s.sealed {
		var t top
		if summaryKey.openJSON(topPlace(), sealed, &t) == nil && t.Version > s.Version {
			s.top = t
		}
	}
	switch {
	case len(s.sealed) == 0:
		s.report(PartSummary, Missing)
	case s.Version == 0:
		s.report(PartSummary, Changed)
	case len(s.sealed) > 1:
		s.report(PartStray, Unexpected)
	}

	groups, strays, err := sealedGroups(ctx, db)
	if err != nil {
		return nil, err
	}
	s.highest = s.Version
	for number := range s.groups {
		rows, err := reader{db, recordKey, s}.rows(ctx, byte(number))
		if err != nil {
			return nil, err
		}
		records := make(map[ID]*storedRecord)
		for id, sealed := range rows {
			records[id] = nil
			var record storedRecord
			if recordKey.openJSON(recordPlace(id), sealed, &record) == nil {
				records[id] = &record
			}
		}
		var listed group
		var problem Problem
		if sealed, found := groups[number]; !found {
			problem = Missing
		} else if summaryKey.openJSON(groupPlace(byte(number)), sealed, &listed) != nil {
			problem = Changed
		}
		s.highest = max(s.highest, s.checkGroup(byte(number), listed, problem, records))
		if err := s.checkFilesOfGroup(byte(number), folder, records); err != nil {
			return nil, err
		}
	}
	if s.highest == 0 {
		return nil, nil
	}

	var nameless int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM records WHERE length(id) != 16`).Scan(&nameless); err != nil {
		return nil, err
	}
	if strays+nameless > 0 {
		s.report(PartStray, Unexpected)
	}

	if s.highest > s.Version {
		if s.Version > 0 {
			s.report(PartSummary, Older)
		}
		s.top = top{Version: s.highest + lostSaves}
	}
	return s, nil
}

// checkGroup compares a group with top and with its records, where nil is a record that cannot be decrypted.
// It returns the highest version it finds.
func (s *summary) checkGroup(number byte, listed group, problem Problem, records map[ID]*storedRecord) (highest int64) {
	// A record that was saved after this version is newer than the group.
	newest := listed.Version
	if listed.Version == s.GroupVersions[number] {
		newest = s.Version
	} else if problem == "" && listed.Version <= s.Version {
		problem = Older
	}
	highest = listed.Version
	for _, record := range records {
		if record != nil {
			highest = max(highest, record.Version)
		}
	}
	if problem == "" && highest > newest {
		problem = Older
	}

	damaged := func(problem Problem, i item) { s.damaged[i.ID] = i.damage(problem) }
	var rebuilt []item
	for id, record := range records {
		index, isListed := listed.search(id)
		i := item{ID: id}
		if isListed {
			i = listed.Items[index]
		}
		switch {
		case record != nil && (record.Version > newest || isListed && record.Version == i.Version):
			rebuilt = append(rebuilt, item{id, record.Version, record.Type, record.Description})
			continue
		case record != nil && !isListed:
			damaged(Unexpected, item{id, record.Version, record.Type, record.Description})
			continue
		case record != nil:
			damaged(Older, i)
		case !isListed && problem == "":
			damaged(Unexpected, i)
		default:
			damaged(Changed, i)
		}
		// No record has version 0, so this one counts as damaged until it is repaired, even if its
		// row is replaced.
		i.Version = 0
		rebuilt = append(rebuilt, i)
	}

	if problem != "" {
		s.report(PartSummary, problem)
		slices.SortFunc(rebuilt, func(a, b item) int { return a.ID.compare(b.ID) })
		s.groups[number] = group{Items: rebuilt}
		return highest
	}
	for _, i := range listed.Items {
		if _, found := records[i.ID]; !found {
			damaged(Missing, i)
		}
	}
	s.groups[number] = listed
	return highest
}

// checkFilesOfGroup looks only at whether each file is there and has the right size.
func (s *summary) checkFilesOfGroup(number byte, folder string, records map[ID]*storedRecord) error {
	for _, i := range s.groups[number].Items {
		if _, damaged := s.damaged[i.ID]; damaged || i.Type.class() != typeFile {
			continue
		}
		file, err := recordFields{i.ID, *records[i.ID]}.file()
		if err != nil {
			s.damaged[i.ID] = i.damage(Changed)
			continue
		}
		problem, err := file.value().stored.problemIn(folder)
		if err != nil {
			return err
		}
		if problem != "" {
			s.damagedFiles[i.ID] = i.damage(problem)
		}
	}
	return nil
}
