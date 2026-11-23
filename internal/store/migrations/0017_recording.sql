-- Automatic match recording with OBS, as one JSON document. The password is kept
-- in plain text because FMS has to answer OBS's challenge with it.
CREATE TABLE recording_settings (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    settings TEXT NOT NULL
);
INSERT INTO recording_settings (id, settings)
VALUES (1, '{"enabled":false,"host":"127.0.0.1","port":4455,"password":"","coverSeconds":3,"stopDelaySeconds":10,"fps":30}');

-- The files OBS reported when FMS stopped a match recording.
CREATE TABLE recordings (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    match_key  TEXT NOT NULL,
    play       INTEGER NOT NULL,
    label      TEXT NOT NULL,
    path       TEXT NOT NULL,
    stopped_at INTEGER NOT NULL
);
