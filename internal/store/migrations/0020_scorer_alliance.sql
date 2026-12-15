-- A scorer account can be bound to one alliance, so its tablet scores only that side.
ALTER TABLE users ADD COLUMN alliance TEXT NOT NULL DEFAULT '' CHECK (alliance IN ('', 'red', 'blue'));
