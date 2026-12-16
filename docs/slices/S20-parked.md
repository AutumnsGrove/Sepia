# S20. Parked

Ideas that are deliberately **not** planned yet. Each has a reason it waits and the prerequisite that would
wake it up. None is built, designed in detail, or mocked. Do not start one without the operator moving it into
a real slice.

| Idea | Why it waits | Wakes up when |
|---|---|---|
| **Theatre and other media** | Autumn doubts she will use theatre; both already log through the Polaris web fallback with no bank | She asks for a provider or a bank |
| **Photos on a review** (a ticket, a bookshelf) | Not needed for v1; the `media` table already exists, so adding them is not a migration | She asks (S18 is dropped) |
| **Season-level TV reviews** | Series-level is enough; the schema already carries `season` | A show where a season matters, and the operator asks |
| **Voice input** | Typing first; browser dictation may already work in the text box | The operator finds typing the bottleneck |
| **Spoiler handling** | Not in v1; no field, no decision check | It starts to matter when sharing is possible |
| **Static public site** (Phase 6) | Private by default; entries carry a `status` field so this needs no migration | The operator decides to publish something |
| **Per-category star ratings** | Decided against: one overall rating only | The operator changes her mind |
| **A spend view** | Spend is recorded per call, not yet shown | The numbers are wanted |
| **Offline reads of her data** (a cache of entries and covers) | The shell worker (issue 96) caches only the build's own files; her words, covers and media are never stored, and caching them needs its own decision and its own line in the privacy rules (`homelab/docs/project-start.md` 2.16) | A real need appears, and the interaction with `hello` version checks and the shell worker's cache is designed |

When one wakes up it gets a numbered slice with the full plan structure, and the status table in
[`README.md`](README.md) is updated in the same commit.
