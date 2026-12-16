-- pragma: foreign_keys=off
-- 0012_website_medium: a website page is a medium of its own.
--
-- S23 adds `website`: a single page is the work, identified by its canonical URL (docs/slices/S23-websites.md).
-- 0001's works CHECK lists the media by hand, and SQLite cannot widen a CHECK in place, so this is its documented
-- table rebuild. It needs foreign key enforcement off for this file only, which the runner grants and then pays for
-- with foreign_key_check and integrity_check before it commits (internal/store/migrate.go).
--
-- Columns, indexes and the search trigger are reproduced exactly, because a rebuild that loses one of them loses a
-- rule the database was enforcing (docs/BUILD.md invariant 4). The search trigger on works is detached and put back
-- by the runner, as for every rebuild.

CREATE TABLE works_new (
    id               TEXT PRIMARY KEY,
    medium           TEXT NOT NULL CHECK (medium IN ('film','tv','book','game','album','podcast','website','theatre','other')),
    title            TEXT NOT NULL,
    original_title   TEXT NOT NULL DEFAULT '',
    year             INTEGER NOT NULL DEFAULT 0 CHECK (year BETWEEN 0 AND 9999),
    creator_json     TEXT NOT NULL DEFAULT '[]',
    details_json     TEXT NOT NULL DEFAULT '{}',
    cover_path       TEXT NOT NULL DEFAULT '',
    cover_source     TEXT NOT NULL DEFAULT '',
    primary_provider TEXT NOT NULL DEFAULT '',
    primary_id       TEXT NOT NULL DEFAULT '',
    verified         INTEGER NOT NULL DEFAULT 0 CHECK (verified IN (0, 1)),
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

INSERT INTO works_new (id, medium, title, original_title, year, creator_json, details_json, cover_path, cover_source,
                       primary_provider, primary_id, verified, created_at, updated_at)
SELECT id, medium, title, original_title, year, creator_json, details_json, cover_path, cover_source,
       primary_provider, primary_id, verified, created_at, updated_at
FROM works;

DROP TABLE works;
ALTER TABLE works_new RENAME TO works;

-- The two works indexes 0001 and 0002 settled on, reproduced with the same shape.
CREATE INDEX works_medium_title ON works (medium, title, year DESC, id);
CREATE INDEX works_title ON works (title);
