package event

import (
	"context"
	"encoding/json"
	"time"
)

// Section names a part of the published event that external sites keep a copy of.
type Section string

// Sections an outbox row can mark as changed.
const (
	SectionTeams     Section = "teams"
	SectionMatches   Section = "matches"
	SectionRankings  Section = "rankings"
	SectionAlliances Section = "alliances"
	SectionAwards    Section = "awards"
)

// AllSections lists every section, for sending everything again.
var AllSections = []Section{SectionTeams, SectionMatches, SectionRankings, SectionAlliances, SectionAwards}

// MarkChanged records in the outbox that published sections changed. Call it in
// the same transaction as the change, so a change is never published without its
// outbox row and a row never refers to a change that was rolled back. The
// uploader builds each payload from the current published state when it sends,
// so a row only says what changed. matchKey is informational and may be empty.
func MarkChanged(ctx context.Context, q Querier, now time.Time, matchKey string, sections ...Section) error {
	data, err := json.Marshal(sections)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, `UPDATE event_settings SET sync_revision = sync_revision + 1 WHERE id = 1`); err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT INTO outbox (created_at, revision, match_key, sections)
		VALUES (?, (SELECT sync_revision FROM event_settings WHERE id = 1), ?, ?)`,
		now.Unix(), matchKey, string(data))
	return err
}
