-- Awards are entered before the ceremony and stay private until announced.
ALTER TABLE awards ADD COLUMN published INTEGER NOT NULL DEFAULT 0;

-- Settings for the sites results are published to, as one JSON document. The
-- secrets are kept in plain text because FMS has to sign requests with them.
CREATE TABLE publish_settings (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    settings TEXT NOT NULL DEFAULT '{}'
);
INSERT INTO publish_settings (id) VALUES (1);

-- How far each site has been brought up to date. A site is behind while the
-- outbox has rows after acked_outbox_id.
CREATE TABLE publish_targets (
    name            TEXT PRIMARY KEY,
    acked_outbox_id INTEGER NOT NULL DEFAULT 0,
    last_attempt_at INTEGER NOT NULL DEFAULT 0,
    last_success_at INTEGER NOT NULL DEFAULT 0,
    last_revision   INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    -- True when the last error will not go away by retrying, such as a bad key.
    -- A newer outbox row than stopped_at_outbox_id tries again.
    stopped         INTEGER NOT NULL DEFAULT 0,
    stopped_at_outbox_id INTEGER NOT NULL DEFAULT 0,
    -- Anything a site's client needs to remember between sends, as JSON.
    memory          TEXT NOT NULL DEFAULT '{}'
);
