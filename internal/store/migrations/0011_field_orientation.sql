-- Which alliance is on the left as seen from the scoring table. Match control, the
-- field monitor and every display follow it unless a display is set to flip.
ALTER TABLE event_settings ADD COLUMN red_on_left INTEGER NOT NULL DEFAULT 0;
