package stationnode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"github.com/penguin04172/rallypilot-fms/internal/messages"
	"time"
)

// ErrInvalid indicates invalid station node input.
var ErrInvalid = errors.New(messages.New("station_node.invalid").String())

// ErrUnknown indicates an unknown node or credential.
var ErrUnknown = errors.New(messages.New("station_node.unknown").String())

// ErrLimit indicates that a connection or report limit was exceeded.
var ErrLimit = errors.New(messages.New("station_node.limit").String())

// Node contains a saved station identity and its live status.
type Node struct {
	ID         string    `json:"id"`
	Station    string    `json:"station"`
	Label      string    `json:"label"`
	TokenHash  []byte    `json:"-"`
	CreatedAt  int64     `json:"createdAt"`
	Online     bool      `json:"online"`
	IP         string    `json:"ip"`
	LastSeen   time.Time `json:"lastSeen"`
	LastReport *Report   `json:"lastReport"`
}

// Store persists station identities and token hashes.
type Store struct{ Database *sql.DB }

func randomHex(size int) (string, error) {
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

// List returns saved station identities ordered by station.
func (store *Store) List(ctx context.Context) ([]Node, error) {
	rows, err := store.Database.QueryContext(ctx,
		`SELECT id,station,label,token_hash,created_at FROM station_nodes ORDER BY station`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nodes := []Node{}
	for rows.Next() {
		var node Node
		if err := rows.Scan(&node.ID, &node.Station, &node.Label, &node.TokenHash, &node.CreatedAt); err != nil {
			return nil, err
		}
		nodes = append(nodes, node)
	}
	return nodes, rows.Err()
}

// Authenticate looks up a node using its bearer token.
func (store *Store) Authenticate(ctx context.Context, token string) (Node, error) {
	nodes, err := store.List(ctx)
	if err != nil {
		return Node{}, err
	}
	hash := sha256.Sum256([]byte(token))
	for _, node := range nodes {
		if subtle.ConstantTimeCompare(hash[:], node.TokenHash) == 1 {
			return node, nil
		}
	}
	return Node{}, ErrUnknown
}

// Save replaces the station occupant atomically with the requested identity.
func (store *Store) Save(ctx context.Context, node Node) error {
	transaction, err := store.Database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if _, err = transaction.ExecContext(ctx,
		`DELETE FROM station_nodes WHERE station=? AND id<>?`, node.Station, node.ID); err != nil {
		return err
	}
	_, err = transaction.ExecContext(ctx,
		`INSERT INTO station_nodes(id,station,label,token_hash,created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET station=excluded.station,label=excluded.label`,
		node.ID, node.Station, node.Label, node.TokenHash, node.CreatedAt)
	if err != nil {
		return err
	}
	return transaction.Commit()
}

// Delete removes a saved station identity.
func (store *Store) Delete(ctx context.Context, id string) error {
	_, err := store.Database.ExecContext(ctx, `DELETE FROM station_nodes WHERE id=?`, id)
	return err
}
