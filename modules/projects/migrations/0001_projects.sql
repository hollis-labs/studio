-- Projects: what work is for (a media project such as Glitch / Channel 404, game dev assets).
-- Times are UTC RFC 3339 with milliseconds, fixed width, so text order is time order. tags is a
-- JSON array of lowercase slugs (the buckets: sandbox, homebrew, game-dev, the-city).
CREATE TABLE projects (
	slug        TEXT PRIMARY KEY,
	name        TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	tags        TEXT NOT NULL DEFAULT '[]',
	status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);

-- Related things, by reference: anything a cite chip can name (tesseract:01M…, registry:project:x,
-- align:ap_…, a path, studio.project:other, design/ast_…). One row per project and reference.
CREATE TABLE links (
	project    TEXT NOT NULL REFERENCES projects (slug),
	ref        TEXT NOT NULL,
	label      TEXT NOT NULL DEFAULT '',
	added_by   TEXT NOT NULL CHECK (added_by IN ('owner', 'agent')),
	created_at TEXT NOT NULL,
	UNIQUE (project, ref)
);

-- Assets assigned to a project by hand. What a project's media calls made is in the media
-- module's ledger, not here.
CREATE TABLE project_assets (
	project  TEXT NOT NULL REFERENCES projects (slug),
	suite    TEXT NOT NULL,
	asset_id TEXT NOT NULL,
	added_at TEXT NOT NULL,
	UNIQUE (project, suite, asset_id)
);
CREATE INDEX project_assets_asset ON project_assets (suite, asset_id);

-- The module's own state: 'current' is the current project's slug. Kept here, not in an owner
-- setting, because the agent may switch it.
CREATE TABLE state (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
