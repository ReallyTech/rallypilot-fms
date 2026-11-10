-- The alliance count and playoff format belong to the event, set before alliance
-- selection starts and locked once it does. Team info can also come from TBA.
ALTER TABLE event_settings ADD COLUMN num_alliances INTEGER NOT NULL DEFAULT 8;
ALTER TABLE event_settings ADD COLUMN playoff_format TEXT NOT NULL DEFAULT 'double_elimination';
ALTER TABLE event_settings ADD COLUMN download_team_info INTEGER NOT NULL DEFAULT 0;
