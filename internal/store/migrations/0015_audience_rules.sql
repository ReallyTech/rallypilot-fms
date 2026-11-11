-- The audience display's automatic switching rules, stored as one JSON document.
-- With no row the screens follow the defaults.
CREATE TABLE audience_rules (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    document TEXT NOT NULL
);
