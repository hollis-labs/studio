-- The spend ledger: one row per paid-generation call the module made or refused.
-- created_at is UTC with fixed-width milliseconds ("2006-01-02T15:04:05.000Z"), so it sorts and
-- compares as text; day is the calendar day in the day_timezone setting at the time of the call.
CREATE TABLE calls (
	id           TEXT PRIMARY KEY,
	created_at   TEXT NOT NULL,
	day          TEXT NOT NULL,
	suite        TEXT NOT NULL,
	tool         TEXT NOT NULL,
	provider     TEXT NOT NULL DEFAULT '',
	model        TEXT NOT NULL DEFAULT '',
	summary      TEXT NOT NULL DEFAULT '',
	estimate_usd REAL NOT NULL DEFAULT 0,
	actual_usd   REAL,
	cost_note    TEXT NOT NULL DEFAULT '',
	status       TEXT NOT NULL CHECK (status IN ('approved_auto', 'approved_by_owner', 'denied', 'done', 'failed', 'unknown')),
	asset_ids    TEXT NOT NULL DEFAULT '[]',
	card_id      TEXT NOT NULL DEFAULT '',
	job_id       TEXT NOT NULL DEFAULT '',
	error        TEXT NOT NULL DEFAULT '',
	updated_at   TEXT NOT NULL
);
CREATE INDEX calls_created ON calls (created_at);
CREATE INDEX calls_status ON calls (status);
