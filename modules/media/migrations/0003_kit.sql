-- A call made with a media Kit records the Kit ref it was pinned to (slug@n, '' for none). Only the
-- ref: the Kit itself stays in the design suite. Rows from before keep ''.
ALTER TABLE calls ADD COLUMN kit TEXT NOT NULL DEFAULT '';
