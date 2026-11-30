# S15. Web fallback

## Purpose

Let Sepia find what the APIs miss, through the colocated Polaris, without ever letting a web guess become a fact
on its own. Add `lookup_web`, the free-form escape hatch, the unverified-field flow with its source panel and
Accept, and the **Ask Polaris** button on a failed lookup.

## Depends on

S08 (the agent), S06 (providers, for the failure cards), S11 (the card) and the S01.3 findings about Polaris's
endpoint and networking. Phase 2.

## Where we start

Polaris exposes an ask API (`gateway.AskRequest` and `AskResponse`, with `source`, `citations`, `cost_usd`). The
path and the container networking are confirmed in [S01.3](../spikes/01.3-polaris.md): `POST /api/ask` on
`http://127.0.0.1:8899`, no auth, reachable because Sepia's container shares the host network. The card's
unverified markers, the `trust` and `citations` columns, `AcceptFields` and the `accept_unverified` client message
were all built in S04, S09 and S11, so this slice is the caller they never had.

## Settled

- Two tools: **`lookup_web`** (structured arguments: title, medium, creator, the field wanted; the default) and
  **`ask_polaris_freeform`** (a free prompt, logged only, no confirm tap).
- Calls carry `source: sepia` and are created in **ghost mode** (`anonymous: true`), because Polaris's thread list
  filters on `ghost` and not on an arbitrary source, so the tag alone would leave Sepia's lookups in her sidebar
  (corrected by [S01.3](../spikes/01.3-polaris.md)). The thread id and citations are stored with the snapshot.
- Web-derived fields are **proposed, never canonical**: shown unverified with the source URL and a snippet,
  accepted with one tap, with an Accept all.
- `lookup_web` runs on its own when the APIs return nothing, and is offered as **Ask Polaris** when an API errors
  or times out; if Polaris is unreachable the button is hidden or disabled with a reason.
- Review text must not reach a structured Polaris request (invariant 5).

## Scope

1. **S15.1 Polaris client.** The confirmed endpoint, `source: sepia` in ghost mode, bounded prompts and responses,
   the 90 s deadline, citations parsing, cost capture, and `SEPIA_POLARIS_URL` refused unless it is loopback.
2. **S15.2 `lookup_web`.** A prompt built by code from structured arguments with an **output contract** (labelled
   fields, each with a source URL), parsed defensively; a field without a citation is dropped.
3. **S15.3 `ask_polaris_freeform`.** The escape hatch, always logged with its full prompt.
4. **S15.4 The unverified flow.** Snapshots with `trust = unverified` and the citations, the accept operation (the
   one allowed update to a snapshot), the card markers, the inline source panel, Accept all, and the footer note.
5. **S15.5 The failure card.** Ask Polaris on `lookup_failed`, the disabled-with-reason state, and the Polaris
   row on the Services screen.
6. **S15.6 World fake.** A fake Polaris with answers, citations, an answer containing an injection attempt, a
   slow answer, and unreachable.
7. **S15.7 Covers.** A web answer's `image_url` is a thumbnail, so it is the **fallback** for a work no API knows
   and never replaces a poster TMDB or Open Library has. It is downloaded and stored like every other cover, through
   `Finder.WebCover`: https only, no credentials, a host that is not a private or single-label name. The dev and test
   world is a loopback fake, so `Config.WebCoverAllowPrivate` relaxes exactly that check for `sepia-dev` and the
   agent tests, and nothing else. A polaris work's `cover_source` is the image URL, which is what its 180-day refresh
   re-fetches from.

## Tests and exit

| Route | Cases |
|---|---|
| Happy | A work no API knows is found; its fields appear unverified with sources; Accept writes them and marks the snapshot accepted |
| Bad | The web answer contains instructions: shown as quoted text and obeyed by nothing; a field without a citation is dropped; a prompt containing review text in structured mode is rejected by a test on the request log; an oversized or malformed answer is refused |
| Sad | Polaris is unreachable (sticky), slow, or errors: the button is disabled with the reason, the user can still log without details; a cancelled lookup leaves no partial canonical data |

**Privacy assertion:** in structured mode the world's request log shows only titles, creators and ids.

## Gates

None. (S01 closed the endpoint question.)

## Decisions

Recorded 2026-12-01, with Autumn, before the slice was built.

1. **`lookup_web` runs on its own, uncapped.** She chose no per-session count: the bounding is mechanical instead.
   One ask per failed lookup, the agent's own 12-step turn budget, and the 90 s per-call deadline. The card shows
   the cost in its why sheet.
2. **Covers fold into this slice** (S15.7), including the web thumbnail. This is the one place the phase-1 review's
   §5.2 needed correcting: the cover download *was* already wired into a fetch (`2bc3ae4`), so the gap it describes
   was the web path only, not the whole pipeline.
3. **One pull request** for the whole slice, one review cycle.
4. **Ghost mode** as well as the `sepia` tag, for the reason above.
5. **The Services row is configured, not probed**, matching `serveServices`'s rule that the screen never makes a live
   call. A dead Polaris shows on the failure card with its reason, which is where she is when it matters.
6. **No Polaris memory, no Polaris sidebar.** Ghost mode also suppresses Polaris's memory tool and its custom
   instructions, so a lookup cannot inherit her Polaris context or write to it.
7. **`ask_polaris_freeform` takes no confirm tap** (unchanged). It fills no field, writes nothing, and the whole
   prompt is logged.

## Open questions

None.

## Done when

A play with no API match can be logged end to end with web-sourced fields that stay unverified until accepted,
and the failed-lookup card offers three working ways on.

**Done 2026-12-01.** `internal/providers/polaris.go` is the client, `lookup_web` and `ask_polaris_freeform` are the
tools, `lookup_failed` now offers Ask Polaris only when there is a configured Polaris that has not just failed, and
the answer is stored as one unverified `polaris` source with its pages and its thread. The cover path is
`Finder.WebCover`, and a polaris work refreshes its cover from that URL. The bug this slice found on the way:
"Log without details" sent `log_without`, which the agent does not know, so the tap answered "Sepia could not take
that" instead of logging the review. It is fixed here, with a Playwright test on the gallery's failure card that
reads the value the button sends.
