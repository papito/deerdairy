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
	ID      ID // only for a record
	hidden[string]
}

// Description is the one the record was saved with. It is empty if it is unknown.
func (d Damage) Description() string { return d.value() }

type Part string

const (
	PartRecord Part = "record"
	// PartSummary means that records can be missing or older without being listed as damage. A repair does not
	// change that, although the protected summary is then intact again.
	PartSummary Part = "protected summary"
	PartKeySlot Part = "key slot"
	// PartStray is something in the database that is not part of a journal. Every repair removes it.
	PartStray Part = "stray row"
)

type Problem string

const (
	Changed    Problem = "changed"
	Missing    Problem = "missing"
	Older      Problem = "older"      // replaced with an older version
	Unexpected Problem = "unexpected" // for example a deleted record that was put back
)

func logDamage(damage []Damage) {
	counts := make(map[Part]int)
	for _, d := range damage {
		counts[d.Part]++
	}
	slog.Info("found damage", "records", counts[PartRecord], "summary", counts[PartSummary],
		"key slots", counts[PartKeySlot], "stray rows", counts[PartStray])
}

func (s *summary) report(part Part, problem Problem) {
	if !slices.ContainsFunc(s.damage, func(d Damage) bool { return d.Part == part && d.Problem == problem }) {
		s.damage = append(s.damage, Damage{part, problem, ID{}, hide("")})
	}
}

// lostSaves is added to the highest known version if the last one is unknown, so that no version is used twice.
const lostSaves = 1 << 32

// check reads the whole journal and compares it with its protected summary. It returns the summary as a repair
// would save it, together with the damage. It returns nil if nothing can be decrypted with these keys.
//
// What can be decrypted is genuine, but can be older than the rest. The versions show what is.
func check(ctx context.Context, db querier, recordKey, summaryKey key) (*summary, error) {
	s := &summary{damaged: make(map[ID]Damage)}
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
	highest := s.Version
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
		highest = max(highest, s.checkGroup(byte(number), listed, problem, records))
	}
	if highest == 0 {
		return nil, nil
	}

	var nameless int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM records WHERE length(id) != 16`).Scan(&nameless); err != nil {
		return nil, err
	}
	if strays+nameless > 0 {
		s.report(PartStray, Unexpected)
	}

	if highest > s.Version {
		if s.Version > 0 {
			s.report(PartSummary, Older)
		}
		s.top = top{Version: highest + lostSaves}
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

	damaged := func(id ID, problem Problem, description string) {
		s.damaged[id] = Damage{PartRecord, problem, id, hide(description)}
	}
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
			damaged(id, Unexpected, record.Description)
			continue
		case record != nil:
			damaged(id, Older, i.Description)
		case !isListed && problem == "":
			damaged(id, Unexpected, "")
		default:
			damaged(id, Changed, i.Description)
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
			damaged(i.ID, Missing, i.Description)
		}
	}
	s.groups[number] = listed
	return highest
}
