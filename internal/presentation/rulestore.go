package presentation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// RuleStore keeps the automatic switching rules across restarts.
type RuleStore struct {
	DB *sql.DB
}

// Load returns the stored rules, or the defaults when none were saved.
func (r RuleStore) Load(ctx context.Context) (AutoSwitch, error) {
	var document string
	err := r.DB.QueryRowContext(ctx, `SELECT document FROM audience_rules WHERE id = 1`).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultAutoSwitch(), nil
	}
	if err != nil {
		return AutoSwitch{}, err
	}
	rules := DefaultAutoSwitch()
	if err := json.Unmarshal([]byte(document), &rules); err != nil {
		return AutoSwitch{}, fmt.Errorf("stored audience rules: %w", err)
	}
	return rules, nil
}

// Save stores the rules. They must already be valid.
func (r RuleStore) Save(ctx context.Context, rules AutoSwitch) error {
	document, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	_, err = r.DB.ExecContext(ctx, `INSERT INTO audience_rules (id, document) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET document = excluded.document`, string(document))
	return err
}
