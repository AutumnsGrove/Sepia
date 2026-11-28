-- An answer can be revised. The old row is never deleted; superseded_at marks it as the answer she replaced, so the
-- card reads the newest one and the record of what she first picked survives (docs/BUILD.md invariant 4).
ALTER TABLE answers ADD COLUMN superseded_at TEXT;

CREATE INDEX answers_current ON answers (entry_id, superseded_at);
