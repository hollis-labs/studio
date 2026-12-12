-- A project may point at a media Kit (its versioned style bible, owned by the design suite): the
-- Kit's slug only, '' for none. The Kit itself is never copied here.
ALTER TABLE projects ADD COLUMN kit TEXT NOT NULL DEFAULT '';
