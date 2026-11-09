-- Station tokens are stored only as SHA-256 digests.
CREATE TABLE station_nodes (
    id TEXT PRIMARY KEY,
    station TEXT NOT NULL UNIQUE,
    label TEXT NOT NULL,
    token_hash BLOB NOT NULL,
    created_at INTEGER NOT NULL
);
