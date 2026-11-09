-- One data directory holds exactly one event, so settings is a single row.
CREATE TABLE event_settings (
    id                INTEGER PRIMARY KEY CHECK (id = 1),
    event_key         TEXT NOT NULL DEFAULT '',
    name              TEXT NOT NULL DEFAULT '',
    -- The game this event plays, and that game's own settings as JSON.
    season_id         TEXT NOT NULL DEFAULT 'frc2026',
    season_options    TEXT NOT NULL DEFAULT '{}',
    -- JSON: phase name to seconds, for phases the event changes from the default.
    phase_seconds     TEXT NOT NULL DEFAULT '{}',
    minor_foul_points INTEGER NOT NULL DEFAULT 5,
    major_foul_points INTEGER NOT NULL DEFAULT 15,
    use_rule_module   INTEGER NOT NULL DEFAULT 1,
    teams_per_alliance INTEGER NOT NULL DEFAULT 3,
    use_driver_stations INTEGER NOT NULL DEFAULT 1,
    backup_limit      INTEGER NOT NULL DEFAULT 1,
    -- Keeps the final ranking tiebreak stable across recalculation.
    ranking_seed      INTEGER NOT NULL DEFAULT 0,
    -- The Scoreboard sync revision. It must survive restarts and only grow.
    sync_revision     INTEGER NOT NULL DEFAULT 0
);

INSERT INTO event_settings (id, ranking_seed) VALUES (1, abs(random()) % 2147483647);

CREATE TABLE teams (
    number      INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    nickname    TEXT NOT NULL DEFAULT '',
    school_name TEXT NOT NULL DEFAULT '',
    city        TEXT NOT NULL DEFAULT '',
    state_prov  TEXT NOT NULL DEFAULT '',
    country     TEXT NOT NULL DEFAULT '',
    robot_name  TEXT NOT NULL DEFAULT '',
    rookie_year INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE matches (
    match_key       TEXT PRIMARY KEY,
    match_type      TEXT NOT NULL CHECK (match_type IN ('practice', 'qualification', 'playoff')),
    number          INTEGER NOT NULL,
    label           TEXT NOT NULL,
    scheduled_time  INTEGER NOT NULL DEFAULT 0,
    -- Six team numbers, R1 to B3; zero is an unfilled slot.
    teams           TEXT NOT NULL DEFAULT '[0,0,0,0,0,0]',
    surrogates      TEXT NOT NULL DEFAULT '[false,false,false,false,false,false]',
    -- Playoff only.
    set_key         TEXT NOT NULL DEFAULT '',
    set_match       INTEGER NOT NULL DEFAULT 0,
    red_seed        INTEGER NOT NULL DEFAULT 0,
    blue_seed       INTEGER NOT NULL DEFAULT 0,
    -- Spare best-of-three matches stay hidden until they are needed.
    hidden          INTEGER NOT NULL DEFAULT 0,
    winner          TEXT NOT NULL DEFAULT '',
    tiebreak_reason TEXT NOT NULL DEFAULT '',
    UNIQUE (match_type, number)
);

-- Every play of a match. The highest committed play_number is the official one.
CREATE TABLE match_results (
    id           INTEGER PRIMARY KEY,
    match_key    TEXT NOT NULL REFERENCES matches (match_key) ON DELETE CASCADE,
    play_number  INTEGER NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('draft', 'committed')),
    -- JSON: the game's own score, the core's fouls and rule calls, each team's card.
    score        TEXT NOT NULL,
    fouls        TEXT NOT NULL DEFAULT '{}',
    rule_calls   TEXT NOT NULL DEFAULT '[]',
    cards        TEXT NOT NULL DEFAULT '{}',
    red_disqualified  INTEGER NOT NULL DEFAULT 0,
    blue_disqualified INTEGER NOT NULL DEFAULT 0,
    teams        TEXT NOT NULL,
    surrogates   TEXT NOT NULL,
    started_at   INTEGER NOT NULL DEFAULT 0,
    confirmed_by TEXT NOT NULL DEFAULT '',
    commit_note  TEXT NOT NULL DEFAULT '',
    committed_at INTEGER NOT NULL DEFAULT 0,
    posted_at    INTEGER NOT NULL DEFAULT 0,
    UNIQUE (match_key, play_number)
);

-- Scores await review one match at a time.
CREATE UNIQUE INDEX match_results_one_draft ON match_results (status) WHERE status = 'draft';

-- Every change to a committed result, newest last.
CREATE TABLE score_edits (
    id         INTEGER PRIMARY KEY,
    result_id  INTEGER NOT NULL REFERENCES match_results (id) ON DELETE CASCADE,
    at         INTEGER NOT NULL,
    actor      TEXT NOT NULL,
    comment    TEXT NOT NULL,
    before_doc TEXT NOT NULL,
    after_doc  TEXT NOT NULL
);

CREATE TABLE rankings (
    team     INTEGER PRIMARY KEY REFERENCES teams (number),
    rank     INTEGER NOT NULL,
    document TEXT NOT NULL
);

CREATE TABLE alliances (
    seed   INTEGER PRIMARY KEY,
    picks  TEXT NOT NULL,
    backup INTEGER NOT NULL DEFAULT 0
);

-- The generated bracket, as a single row.
CREATE TABLE playoff_bracket (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    document TEXT NOT NULL
);

CREATE TABLE awards (
    award_key TEXT PRIMARY KEY,
    name      TEXT NOT NULL,
    team      INTEGER NOT NULL DEFAULT 0,
    person    TEXT NOT NULL DEFAULT ''
);

-- Marks what must be sent to external sites. Step 6 builds each payload from the
-- current posted state when sending, so a row only records what changed.
CREATE TABLE outbox (
    id         INTEGER PRIMARY KEY,
    created_at INTEGER NOT NULL,
    revision   INTEGER NOT NULL,
    match_key  TEXT NOT NULL DEFAULT '',
    sections   TEXT NOT NULL,
    sent_at    INTEGER NOT NULL DEFAULT 0
);
