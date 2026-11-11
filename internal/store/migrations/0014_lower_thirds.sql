-- Awards keep the order they were entered in, and say whether staff entered them
-- or the finished playoffs created them.
ALTER TABLE awards ADD COLUMN kind TEXT NOT NULL DEFAULT 'judged';
ALTER TABLE awards ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
UPDATE awards SET position = rowid;

-- Captions for the broadcast. Saving an award adds its own, tied by award_key;
-- the rest are entered by hand and have an empty award_key.
CREATE TABLE lower_thirds (
    id          INTEGER PRIMARY KEY,
    top_text    TEXT NOT NULL DEFAULT '',
    bottom_text TEXT NOT NULL DEFAULT '',
    position    INTEGER NOT NULL DEFAULT 0,
    award_key   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX lower_thirds_award ON lower_thirds (award_key);
