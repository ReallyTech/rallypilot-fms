-- Team signs (ReallyBox) paired with this FMS. The token itself is never stored,
-- only its hash; a sign proves itself with the token it was given at pairing.
CREATE TABLE teamsigns (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    station    TEXT NOT NULL DEFAULT '',
    device_id  TEXT NOT NULL DEFAULT '',
    token_hash BLOB NOT NULL,
    created_at INTEGER NOT NULL
);
