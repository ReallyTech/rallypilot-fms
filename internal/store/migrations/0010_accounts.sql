-- Accounts gain the score entry role and a last login time. SQLite cannot change a
-- CHECK constraint, so the table is rebuilt. Dropping the old table also ends every
-- session (they cascade), so everyone signs in again once after this upgrade.
CREATE TABLE users_rebuilt (
    id            INTEGER PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('admin', 'fta', 'scorekeeper', 'head_ref', 'referee', 'scorer')),
    disabled      INTEGER NOT NULL DEFAULT 0,
    created_at    INTEGER NOT NULL,
    last_login_at INTEGER NOT NULL DEFAULT 0
);
INSERT INTO users_rebuilt (id, username, password_hash, role, disabled, created_at)
    SELECT id, username, password_hash, role, disabled, created_at FROM users;
DROP TABLE users;
ALTER TABLE users_rebuilt RENAME TO users;

-- A session ends after a stretch without activity, and in any case after a fixed
-- time from sign-in, so a tablet left behind does not stay signed in for good.
ALTER TABLE sessions ADD COLUMN last_seen_at INTEGER NOT NULL DEFAULT 0;

CREATE TABLE auth_settings (
    id                   INTEGER PRIMARY KEY CHECK (id = 1),
    session_idle_minutes INTEGER NOT NULL DEFAULT 240
);
INSERT INTO auth_settings (id) VALUES (1);
