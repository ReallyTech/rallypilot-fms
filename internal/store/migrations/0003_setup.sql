CREATE TABLE schedule_activation (
 match_type TEXT PRIMARY KEY CHECK(match_type IN ('practice','qualification','playoff')),
 active INTEGER NOT NULL DEFAULT 0
);
INSERT INTO schedule_activation VALUES ('practice',0),('qualification',0),('playoff',0);
CREATE TABLE event_logo (id INTEGER PRIMARY KEY CHECK(id=1), wide BLOB NOT NULL, square BLOB NOT NULL);
-- Which schedule levels are public and playable, and the event's rendered logos.
-- Triggers keep activation true to the matches, however they are written: a bracket
-- is decided once generated, and a regenerated schedule must be activated again.
-- Bracket matches can also be created by result progression outside event.Store.
CREATE TRIGGER activate_playoff AFTER INSERT ON matches WHEN NEW.match_type='playoff'
BEGIN UPDATE schedule_activation SET active=1 WHERE match_type='playoff'; END;
CREATE TRIGGER deactivate_schedule AFTER DELETE ON matches
BEGIN UPDATE schedule_activation SET active=0 WHERE match_type=OLD.match_type; END;
