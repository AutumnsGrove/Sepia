-- 0013_harbor_link: a doorway hands work metadata to a session and gets a namespaced ref back.
--
-- S24 adds the Harbor link (docs/slices/S24-the-harbor-link.md). A session created from a doorway stores the
-- validated work metadata seed it arrived with; an entry born from that session carries the namespaced external_ref
-- so the doorway can look its review up without storing a copy of the link (PLAN.md 6).
--
-- Both are additive with an empty default, so every session and entry that already exists is unchanged and has no
-- ref. The ref lookup is exact on a non-empty value, so a partial index keeps every empty row out of it.

ALTER TABLE sessions ADD COLUMN seed_json TEXT NOT NULL DEFAULT '{}';

ALTER TABLE entries ADD COLUMN external_ref TEXT NOT NULL DEFAULT '';

CREATE INDEX entries_external_ref ON entries (external_ref, finished_on DESC, id DESC)
    WHERE external_ref <> '' AND status = 'saved' AND deleted_at IS NULL;
