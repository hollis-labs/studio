-- The index of the suites' assets: one row per (suite, asset_id), the list fields as
-- <suite>_assets_list gives them plus the full manifest's fields from <suite>_assets_get.
-- list_hash is a hash of the list fields: a row whose hash is unchanged is not read again.
-- manifest_ok is 1 once the full manifest has been read for the current list fields.
-- missing is 1 for an asset the suite no longer lists (kept, so lineage still names it).
-- Times are as the suites write them (UTC, "2006-01-02T15:04:05Z"), so they sort as text.
CREATE TABLE assets (
	suite        TEXT NOT NULL,
	asset_id     TEXT NOT NULL,
	created_at   TEXT NOT NULL DEFAULT '',
	kind         TEXT NOT NULL DEFAULT '',
	format       TEXT NOT NULL DEFAULT '',
	width        INTEGER,
	height       INTEGER,
	duration_s   REAL,
	provider     TEXT NOT NULL DEFAULT '',
	model        TEXT NOT NULL DEFAULT '',
	tool         TEXT NOT NULL DEFAULT '',
	prompt       TEXT NOT NULL DEFAULT '',
	file         TEXT NOT NULL DEFAULT '',
	parents      TEXT NOT NULL DEFAULT '[]',
	list_hash    TEXT NOT NULL DEFAULT '',
	manifest_ok  INTEGER NOT NULL DEFAULT 0,
	cost_usd     REAL,
	cost_note    TEXT NOT NULL DEFAULT '',
	params       TEXT NOT NULL DEFAULT '{}',
	job_id       TEXT NOT NULL DEFAULT '',
	sha256       TEXT NOT NULL DEFAULT '',
	bytes        INTEGER,
	mime         TEXT NOT NULL DEFAULT '',
	license_note TEXT NOT NULL DEFAULT '',
	ai_generated INTEGER,
	synced_at    TEXT NOT NULL,
	missing      INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (suite, asset_id)
);
CREATE INDEX assets_created ON assets (created_at);
CREATE INDEX assets_id ON assets (asset_id);
