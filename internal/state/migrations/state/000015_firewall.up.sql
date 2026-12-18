ALTER TABLE endpoints ADD COLUMN allowed_cidrs TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS dest_rules (
    id          TEXT PRIMARY KEY,
    position    INTEGER NOT NULL,
    pattern     TEXT NOT NULL,
    ports       TEXT NOT NULL DEFAULT '',
    action      TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS dest_rules_settings (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    default_action TEXT NOT NULL
);
