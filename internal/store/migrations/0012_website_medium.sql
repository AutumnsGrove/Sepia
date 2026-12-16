-- pragma: foreign_keys=off
-- 0012_website_medium: a website page is a medium of its own.
--
-- S23 adds `website`: a single page is the work, identified by its canonical URL (docs/slices/S23-websites.md).
-- 0001's works CHECK lists the media by hand, and SQLite cannot widen a CHECK in place, so this is its documented
-- table rebuild. It needs foreign key enforcement off for this file only, which the runner grants and then pays for
-- with foreign_key_check and integrity_check before it commits (internal/store/migrate.go).
--
-- Columns, indexes and the search triggers are reproduced exactly, because a rebuild that loses one of them loses a
-- rule the database was enforcing (docs/BUILD.md invariant 4). The search triggers name works from entries as well as
-- from works, so all four are dropped before the table goes and recreated after it is back; the runner also detaches
-- them around a rebuild, and restoring them here is what works both there and in a raw sqlite3 schema load.

DROP TRIGGER IF EXISTS entries_fts_insert;
DROP TRIGGER IF EXISTS entries_fts_update;
DROP TRIGGER IF EXISTS entries_fts_answer;
DROP TRIGGER IF EXISTS entries_fts_work_title;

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

-- The four search-index triggers from 0010, reproduced verbatim so search keeps following saved entries and work
-- titles after the rebuild.
CREATE TRIGGER entries_fts_insert AFTER INSERT ON entries
WHEN NEW.status = 'saved' AND NEW.deleted_at IS NULL
BEGIN
    INSERT INTO entries_fts (entry_id, title, body, answers)
    SELECT e.id, w.title, e.body,
           COALESCE((SELECT group_concat(j.value, ' ')
                     FROM answers a, json_each(a.answer_json) j
                     WHERE a.entry_id = e.id), '')
    FROM entries e JOIN works w ON w.id = e.work_id
    WHERE e.id = NEW.id;
END;

CREATE TRIGGER entries_fts_update AFTER UPDATE OF status, deleted_at, body ON entries
BEGIN
    DELETE FROM entries_fts WHERE entry_id = OLD.id;
    INSERT INTO entries_fts (entry_id, title, body, answers)
    SELECT e.id, w.title, e.body,
           COALESCE((SELECT group_concat(j.value, ' ')
                     FROM answers a, json_each(a.answer_json) j
                     WHERE a.entry_id = e.id), '')
    FROM entries e JOIN works w ON w.id = e.work_id
    WHERE e.id = NEW.id AND e.status = 'saved' AND e.deleted_at IS NULL;
END;

CREATE TRIGGER entries_fts_answer AFTER INSERT ON answers
BEGIN
    DELETE FROM entries_fts WHERE entry_id = NEW.entry_id;
    INSERT INTO entries_fts (entry_id, title, body, answers)
    SELECT e.id, w.title, e.body,
           COALESCE((SELECT group_concat(j.value, ' ')
                     FROM answers a, json_each(a.answer_json) j
                     WHERE a.entry_id = e.id), '')
    FROM entries e JOIN works w ON w.id = e.work_id
    WHERE e.id = NEW.entry_id AND e.status = 'saved' AND e.deleted_at IS NULL;
END;

CREATE TRIGGER entries_fts_work_title AFTER UPDATE OF title ON works
BEGIN
    DELETE FROM entries_fts WHERE entry_id IN (SELECT id FROM entries WHERE work_id = NEW.id);
    INSERT INTO entries_fts (entry_id, title, body, answers)
    SELECT e.id, w.title, e.body,
           COALESCE((SELECT group_concat(j.value, ' ')
                     FROM answers a, json_each(a.answer_json) j
                     WHERE a.entry_id = e.id), '')
    FROM entries e JOIN works w ON w.id = e.work_id
    WHERE w.id = NEW.id AND e.status = 'saved' AND e.deleted_at IS NULL;
END;
