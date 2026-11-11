-- Breaks planned ahead of time. Each one runs before a match: the countdown starts
-- when the match before it posts its result and the next match loads.
CREATE TABLE planned_breaks (
    id               INTEGER PRIMARY KEY,
    match_type       TEXT NOT NULL,
    before_match_key TEXT NOT NULL UNIQUE,
    seconds          INTEGER NOT NULL CHECK (seconds > 0),
    -- Shown on the audience countdown, in English like the rest of that screen.
    label            TEXT NOT NULL,
    -- Unix seconds the countdown began; zero until then, so a replay does not run it again.
    started_at       INTEGER NOT NULL DEFAULT 0
);
