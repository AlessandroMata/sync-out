DROP TABLE IF EXISTS dest_rules_settings;
DROP TABLE IF EXISTS dest_rules;
ALTER TABLE endpoints DROP COLUMN allowed_cidrs;
