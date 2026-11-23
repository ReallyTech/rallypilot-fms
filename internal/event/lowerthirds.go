package event

import (
	"context"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxLowerThirdTextLength keeps a caption on one line of the broadcast.
const maxLowerThirdTextLength = 120

// LowerThird is a saved broadcast caption. AwardKey names the award that added it;
// it is empty for captions entered by hand.
type LowerThird struct {
	ID         int64  `json:"id"`
	TopText    string `json:"topText"`
	BottomText string `json:"bottomText"`
	AwardKey   string `json:"awardKey,omitempty"`
}

// LowerThirds returns the captions in the order they are shown.
func (s *Store) LowerThirds(ctx context.Context) ([]LowerThird, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, top_text, bottom_text, award_key FROM lower_thirds
		ORDER BY position, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	captions := []LowerThird{}
	for rows.Next() {
		var caption LowerThird
		if err := rows.Scan(&caption.ID, &caption.TopText, &caption.BottomText, &caption.AwardKey); err != nil {
			return nil, err
		}
		captions = append(captions, caption)
	}
	return captions, rows.Err()
}

func checkLowerThird(caption *LowerThird) error {
	caption.TopText = strings.TrimSpace(caption.TopText)
	caption.BottomText = strings.TrimSpace(caption.BottomText)
	if caption.TopText == "" && caption.BottomText == "" {
		return messages.Wrap(ErrInvalid, "lower_third.empty")
	}
	if utf8.RuneCountInString(caption.TopText) > maxLowerThirdTextLength ||
		utf8.RuneCountInString(caption.BottomText) > maxLowerThirdTextLength {
		return messages.Wrap(ErrInvalid, "lower_third.too_long", "max", maxLowerThirdTextLength)
	}
	return nil
}

// SaveLowerThird adds a caption at the end, or changes the text of one when its ID
// is given.
func (s *Store) SaveLowerThird(ctx context.Context, caption LowerThird) (LowerThird, error) {
	if err := checkLowerThird(&caption); err != nil {
		return LowerThird{}, err
	}
	if caption.ID == 0 {
		result, err := s.db.ExecContext(ctx, `INSERT INTO lower_thirds (top_text, bottom_text, position)
			VALUES (?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM lower_thirds))`, caption.TopText, caption.BottomText)
		if err != nil {
			return LowerThird{}, err
		}
		caption.ID, err = result.LastInsertId()
		caption.AwardKey = ""
		return caption, err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE lower_thirds SET top_text = ?, bottom_text = ? WHERE id = ?`,
		caption.TopText, caption.BottomText, caption.ID)
	if err != nil {
		return LowerThird{}, err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return LowerThird{}, err
	} else if changed == 0 {
		return LowerThird{}, ErrNotFound
	}
	err = s.db.QueryRowContext(ctx, `SELECT award_key FROM lower_thirds WHERE id = ?`, caption.ID).Scan(&caption.AwardKey)
	return caption, err
}

// DeleteLowerThird removes a caption.
func (s *Store) DeleteLowerThird(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM lower_thirds WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if removed, err := result.RowsAffected(); err != nil {
		return err
	} else if removed == 0 {
		return ErrNotFound
	}
	return nil
}

// MoveLowerThird swaps a caption with the one above or below it.
func (s *Store) MoveLowerThird(ctx context.Context, id int64, up bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM lower_thirds ORDER BY position, id`)
	if err != nil {
		return err
	}
	ids := []int64{}
	for rows.Next() {
		var current int64
		if err := rows.Scan(&current); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, current)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	index := slices.Index(ids, id)
	if index < 0 {
		return ErrNotFound
	}
	other := index + 1
	if up {
		other = index - 1
	}
	if other < 0 || other >= len(ids) {
		return nil
	}
	ids[index], ids[other] = ids[other], ids[index]
	for position, current := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE lower_thirds SET position = ? WHERE id = ?`, position+1, current); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// replaceAwardLowerThirds swaps an award's captions for new ones, keeping their
// place in the list; a new award's captions go at the end.
func replaceAwardLowerThirds(ctx context.Context, q Querier, awardKey string, captions []LowerThird) error {
	var position int
	err := q.QueryRowContext(ctx, `SELECT COALESCE(MIN(position), 0) FROM lower_thirds WHERE award_key = ?`, awardKey).
		Scan(&position)
	if err != nil {
		return err
	}
	if position == 0 {
		if err := q.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), 0) + 1 FROM lower_thirds`).Scan(&position); err != nil {
			return err
		}
	} else {
		// Make room right after the old ones for any extra caption.
		var count int
		if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM lower_thirds WHERE award_key = ?`, awardKey).Scan(&count); err != nil {
			return err
		}
		if extra := len(captions) - count; extra > 0 {
			if _, err := q.ExecContext(ctx, `UPDATE lower_thirds SET position = position + ? WHERE position >= ? AND award_key <> ?`,
				extra, position+count, awardKey); err != nil {
				return err
			}
		}
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM lower_thirds WHERE award_key = ?`, awardKey); err != nil {
		return err
	}
	for index, caption := range captions {
		if _, err := q.ExecContext(ctx, `INSERT INTO lower_thirds (top_text, bottom_text, position, award_key)
			VALUES (?, ?, ?, ?)`, caption.TopText, caption.BottomText, position+index, awardKey); err != nil {
			return err
		}
	}
	return nil
}
