-- The live alliance selection, as JSON, so a restart mid-ceremony continues it.
CREATE TABLE alliance_selection (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    document TEXT NOT NULL
);

-- An alliance can bring in several backup teams when the event allows it.
ALTER TABLE alliances ADD COLUMN backups TEXT NOT NULL DEFAULT '[]';
ALTER TABLE alliances DROP COLUMN backup;
