-- Stage: scripted demos of Studio, recorded in a disposable instance. Times are UTC RFC 3339 with
-- milliseconds, fixed width, so text order is time order.

-- A scenario: a short list of steps (a JSON array, validated by the module) at one width.
CREATE TABLE scenarios (
	id          TEXT PRIMARY KEY,
	title       TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	width       INTEGER NOT NULL CHECK (width IN (1280, 390)),
	steps       TEXT NOT NULL DEFAULT '[]',
	created_by  TEXT NOT NULL CHECK (created_by IN ('owner', 'agent')),
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);

-- A run: one recording of a scenario as it was when the run was asked for (scenario, a JSON
-- snapshot {title, description, width, steps}; scenario_id is '' for inline steps). Its files are
-- under <data>/modules/stage/runs/<id>/ (the *_rel columns name them inside that directory).
-- tmp_dir is the run's throwaway root (the disposable instance's HOME and data, Chrome's
-- profile) while it runs, so a run cut short by a restart is cleaned up at the next start.
CREATE TABLE runs (
	id          TEXT PRIMARY KEY,
	scenario_id TEXT NOT NULL DEFAULT '',
	scenario    TEXT NOT NULL,
	width       INTEGER NOT NULL CHECK (width IN (1280, 390)),
	status      TEXT NOT NULL CHECK (status IN ('queued', 'running', 'done', 'failed', 'cancelled')),
	created_by  TEXT NOT NULL DEFAULT 'owner' CHECK (created_by IN ('owner', 'agent')),
	created_at  TEXT NOT NULL,
	started_at  TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	error       TEXT NOT NULL DEFAULT '',
	video_rel   TEXT NOT NULL DEFAULT '',
	steps_rel   TEXT NOT NULL DEFAULT '',
	poster_rel  TEXT NOT NULL DEFAULT '',
	tmp_dir     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX runs_scenario ON runs (scenario_id, created_at);
CREATE INDEX runs_status ON runs (status, created_at);
