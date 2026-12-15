package event

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// AwardKind says where an award came from.
type AwardKind string

const (
	// AwardJudged is entered by staff.
	AwardJudged AwardKind = "judged"
	// AwardWinner and AwardFinalist are created when the playoffs finish, one per
	// team on the winning and the finalist alliance.
	AwardWinner   AwardKind = "winner"
	AwardFinalist AwardKind = "finalist"
)

// Names of the awards the finished playoffs create. They match the names The Blue
// Alliance recognises.
const (
	winnerAwardName   = "Winner"
	finalistAwardName = "Finalist"
)

// maxAwardNameLength keeps a name short enough for a lower third.
const maxAwardNameLength = 80

// Award is an event award. Winners are entered before the ceremony, so an award
// stays private until Published, which only the awards upload does.
type Award struct {
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	Team      int       `json:"team,omitempty"`
	Person    string    `json:"person,omitempty"`
	Kind      AwardKind `json:"kind"`
	Published bool      `json:"published"`
}

// WithoutWinner returns the award with its winner removed, for the public before
// it is published.
func (a Award) WithoutWinner() Award {
	a.Team, a.Person = 0, ""
	return a
}

// ListAwards returns awards in the order they were entered.
func (s *Store) ListAwards(ctx context.Context) ([]Award, error) {
	return ListAwards(ctx, s.db)
}

// ListAwards returns awards in the order they were entered.
func ListAwards(ctx context.Context, q Querier) ([]Award, error) {
	rows, err := q.QueryContext(ctx, `SELECT award_key, name, team, person, kind, published FROM awards
		ORDER BY position, award_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	awards := []Award{}
	for rows.Next() {
		var a Award
		if err := rows.Scan(&a.Key, &a.Name, &a.Team, &a.Person, &a.Kind, &a.Published); err != nil {
			return nil, err
		}
		awards = append(awards, a)
	}
	return awards, rows.Err()
}

// SaveAward adds an award, or changes one when its key is given, together with its
// lower thirds: one with only the award's name, to introduce it, and one naming
// who won. Saving does not publish anything; the awards upload does.
func (s *Store) SaveAward(ctx context.Context, award Award) (Award, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Award{}, err
	}
	defer tx.Rollback()
	saved, err := saveAward(ctx, tx, award, true)
	if err != nil {
		return Award{}, err
	}
	return saved, tx.Commit()
}

func saveAward(ctx context.Context, q Querier, award Award, withIntro bool) (Award, error) {
	award.Name = strings.TrimSpace(award.Name)
	award.Person = strings.TrimSpace(award.Person)
	if award.Name == "" {
		return Award{}, messages.Wrap(ErrInvalid, "award.name_required")
	}
	if utf8.RuneCountInString(award.Name) > maxAwardNameLength || utf8.RuneCountInString(award.Person) > maxAwardNameLength {
		return Award{}, messages.Wrap(ErrInvalid, "award.too_long", "max", maxAwardNameLength)
	}
	var team *Team
	if award.Team != 0 {
		found, err := findTeam(ctx, q, award.Team)
		if err != nil {
			return Award{}, err
		}
		team = found
	}

	if award.Key == "" {
		award.Key = newAwardKey()
		if award.Kind == "" {
			award.Kind = AwardJudged
		}
		award.Published = false
		if _, err := q.ExecContext(ctx, `INSERT INTO awards (award_key, name, team, person, kind, published, position)
			VALUES (?, ?, ?, ?, ?, 0, (SELECT COALESCE(MAX(position), 0) + 1 FROM awards))`,
			award.Key, award.Name, award.Team, award.Person, award.Kind); err != nil {
			return Award{}, err
		}
	} else {
		// The kind and whether it was uploaded stay as stored.
		err := q.QueryRowContext(ctx, `SELECT kind, published FROM awards WHERE award_key = ?`, award.Key).
			Scan(&award.Kind, &award.Published)
		if errors.Is(err, sql.ErrNoRows) {
			return Award{}, ErrNotFound
		}
		if err != nil {
			return Award{}, err
		}
		if _, err := q.ExecContext(ctx, `UPDATE awards SET name = ?, team = ?, person = ? WHERE award_key = ?`,
			award.Name, award.Team, award.Person, award.Key); err != nil {
			return Award{}, err
		}
	}

	captions := []LowerThird{}
	if withIntro {
		captions = append(captions, LowerThird{TopText: award.Name})
	}
	captions = append(captions, LowerThird{TopText: award.Name, BottomText: awardeeText(award, team)})
	if err := replaceAwardLowerThirds(ctx, q, award.Key, captions); err != nil {
		return Award{}, err
	}
	return award, nil
}

// awardeeText names who won, the way the lower third shows it.
func awardeeText(award Award, team *Team) string {
	if team == nil {
		if award.Person == "" {
			return "(No awardee assigned yet)"
		}
		return award.Person
	}
	teamText := fmt.Sprintf("Team %d", team.Number)
	// A team without a real name is often listed as "Team 1003"; it is not said twice.
	if name := cmp.Or(team.Nickname, team.Name); name != "" && !strings.EqualFold(name, teamText) {
		teamText += ", " + name
	}
	if award.Person == "" {
		return teamText
	}
	return award.Person + " – " + teamText
}

func findTeam(ctx context.Context, q Querier, number int) (*Team, error) {
	teams, err := ListTeams(ctx, q)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(teams, func(team Team) bool { return team.Number == number })
	if index < 0 {
		return nil, messages.Wrap(ErrInvalid, "team.not_in_event", "team", number)
	}
	return &teams[index], nil
}

func newAwardKey() string {
	random := make([]byte, 8)
	// rand.Read never fails on supported platforms.
	_, _ = rand.Read(random)
	return "award-" + hex.EncodeToString(random)
}

// DeleteAward removes an award and its lower thirds.
func (s *Store) DeleteAward(ctx context.Context, key string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `DELETE FROM awards WHERE award_key = ?`, key)
	if err != nil {
		return err
	}
	if removed, err := result.RowsAffected(); err != nil {
		return err
	} else if removed == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM lower_thirds WHERE award_key = ?`, key); err != nil {
		return err
	}
	return tx.Commit()
}

// PublishAwards makes every award public and sends them all to the external sites.
// It is meant for after the event, and can be repeated after a correction.
func (s *Store) PublishAwards(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM awards`).Scan(&count); err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, messages.Wrap(ErrConflict, "award.none")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE awards SET published = 1`); err != nil {
		return 0, err
	}
	if err := MarkChanged(ctx, tx, time.Now(), "", SectionAwards); err != nil {
		return 0, err
	}
	return count, tx.Commit()
}

// ReplacePlayoffAwards keeps the Winner and Finalist awards in step with the
// finished playoffs, one award per team, finalists first since they are usually
// presented first. Empty lists remove them, such as when a final is replayed.
// Awards that already name the same teams are left alone, so renaming them sticks.
func ReplacePlayoffAwards(ctx context.Context, q Querier, winners, finalists []int) error {
	current := map[AwardKind][]int{}
	keys := []string{}
	rows, err := q.QueryContext(ctx, `SELECT award_key, kind, team FROM awards WHERE kind IN (?, ?)
		ORDER BY position, award_key`, AwardWinner, AwardFinalist)
	if err != nil {
		return err
	}
	for rows.Next() {
		var key string
		var kind AwardKind
		var team int
		if err := rows.Scan(&key, &kind, &team); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, key)
		current[kind] = append(current[kind], team)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if slices.Equal(current[AwardWinner], winners) && slices.Equal(current[AwardFinalist], finalists) {
		return nil
	}
	for _, key := range keys {
		if _, err := q.ExecContext(ctx, `DELETE FROM awards WHERE award_key = ?`, key); err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM lower_thirds WHERE award_key = ?`, key); err != nil {
			return err
		}
	}
	add := func(kind AwardKind, name string, teams []int) error {
		for index, team := range teams {
			award := Award{Name: name, Team: team, Kind: kind}
			// Only the first team's award introduces it; the rest only name a team.
			if _, err := saveAward(ctx, q, award, index == 0); err != nil {
				return err
			}
		}
		return nil
	}
	if err := add(AwardFinalist, finalistAwardName, finalists); err != nil {
		return err
	}
	return add(AwardWinner, winnerAwardName, winners)
}
