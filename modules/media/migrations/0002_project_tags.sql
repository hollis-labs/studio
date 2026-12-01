-- Every call records the project it was made under (its slug, '' for none) and its tags (a JSON
-- array of lowercase slugs: the project's tags and the call's own, copied at call time, so a
-- later change to the project leaves the history as it was). Rows from before keep project ''.
ALTER TABLE calls ADD COLUMN project TEXT NOT NULL DEFAULT '';
ALTER TABLE calls ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';
CREATE INDEX calls_project ON calls (project);
