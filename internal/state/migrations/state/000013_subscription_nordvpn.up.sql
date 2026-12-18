ALTER TABLE subscriptions ADD COLUMN nord_private_key TEXT NOT NULL DEFAULT '';
ALTER TABLE subscriptions ADD COLUMN nord_country_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE subscriptions ADD COLUMN nord_max_connections INTEGER NOT NULL DEFAULT 0;
