-- Nexus for FRC, as one JSON document. The keys are kept in plain text because
-- FMS sends them to Nexus with every request.
CREATE TABLE nexus_settings (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    settings TEXT NOT NULL
);
INSERT INTO nexus_settings (id, settings)
VALUES (1, '{"enabled":false,"eventCode":"","apiKey":"","autoQueue":false,"autoQueueKey":"","lineups":true}');

-- Matches whose lineup the scorekeeper changed by hand, which Nexus then leaves alone.
CREATE TABLE nexus_manual_lineups (
    match_key TEXT PRIMARY KEY
);
