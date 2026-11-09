-- Operator-named screens. A row stays until an operator deletes it.
CREATE TABLE displays (
    id     TEXT PRIMARY KEY,
    label  TEXT NOT NULL,
    type   TEXT NOT NULL,
    params TEXT NOT NULL
);
