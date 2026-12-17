# The session protocol

How the browser and the Go service talk during a session. Specified before code because the UI mockups
must show every state this protocol can produce. Decisions are from the 2026-10-31 planning session.

Principles, in the order they matter:

1. **A small Sepia vocabulary.** The browser never sees nova's events. The service translates them
   (section 7), so a nova change cannot break the frontend.
2. **The server owns the state.** The socket is a window onto a session, not the session itself. A turn
   keeps running if the phone sleeps, and a reconnecting client catches up.
3. **Snapshots, not patches.** The draft card is small, so every change sends the whole card with a
   version number.
4. **Everything the UI asks the user is one mechanism:** an `interaction_request` answered by an
   `interaction_response`.

## 1. Connection

- `GET /ws/sessions/{session_id}?last_seq=N` upgrades to a WebSocket. `last_seq` is the highest sequence
  number the client has seen (0 for a fresh connection).
- **One socket per open session.** Library, drafts count, search and entry pages are plain REST that
  refresh when the app regains focus. A new session is created with `POST /api/sessions`
  (`{kind: "entry" | "general", title?, seed?}`) before connecting. A `seed` is work metadata only
  (`medium`, `title`, `creator`, `year`, `url`, `cover_url`, `ref`), never review text: it is stored on
  the session (S24), never becomes one of her messages and never feeds body spans. A seeded entry session
  applies the seed once when it opens, without a user message; nothing is saved by the seed.
- **Host and Origin checks.** `Host` is checked against an allow-list on every request (the tailnet name and
  loopback), which defeats DNS rebinding, where `Origin` and `Host` are both the attacker's name.
- **Origin check on the upgrade, and on every state-changing request.** Browsers do not apply the
  same-origin rule to WebSockets, and this app has no login, so a hostile page opened on a phone that is
  on the tailnet could otherwise reach it. The service accepts only its own origin
  (`https://lepotato.taild95077.ts.net:8893`, and `http://localhost:*` in dev). JSON POSTs also require
  `Content-Type: application/json`, which a cross-site form cannot send. **Reads are the one exception**
  (S24): a configured list of exact read-only origins (`SEPIA_READ_ORIGINS`, Harbor) may `GET`/`HEAD` the
  `/api/` reads with `Access-Control-Allow-Origin` and `Vary: Origin`; never a state-changing route or
  the socket, never credentials, never `*`.
- **Heartbeat.** The server sends a ping every 20 s. A client that hears nothing for 45 s treats the
  socket as dead and reconnects.
- **Reconnect.** Backoff of 0.5, 1, 2, 4, 8 s, capped at 15 s, with jitter, and an immediate attempt when
  the page becomes visible again (the phone woke up). Always with the current `last_seq`.
- **A turn does not depend on the socket.** If the client disappears mid-reply, the server finishes the
  turn and logs the events. Stopping is explicit (`stop`).

## 2. Envelope

Every server message is one JSON object:

```json
{ "seq": 41, "type": "text_delta", "session_id": "s_8f2", "ts": "2026-10-31T14:03:22Z", "data": { } }
```

- **Persisted events** carry a `seq`, strictly increasing within the session, and are replayed on resume.
- **Live-only events** have `"seq": null`, are never replayed, and a client must treat their absence as
  normal. (The same convention Polaris uses for `cost_update`.)

Every client message carries a `client_msg_id` (a UUID the client makes), so a retry after a reconnect
cannot be applied twice.

**Money is always two numbers.** A call reports what it consumed and where that figure came from: the
provider's own report, a plan's allowance, or Sepia's price-list estimate. A covered call is not money spent,
so every cost on the wire carries `total_usd` and `covered_usd` together, and an estimated total says so. A
screen that shows only the total would bill her for an allowance she has already paid for.

## 3. Server to client

| Type | Persisted | Data | Meaning |
|---|---|---|---|
| `hello` | no | `session`, `state`, `draft` (latest snapshot or null), `open_interactions[]`, `head_seq`, `full_state`, `server_version` | Sent first on every connect. If `full_state` is true the client rebuilds from this and ignores replay (the log was compacted past `last_seq`). If `server_version` differs from the version the page was loaded with, the client reloads, so an old frontend never talks to a new server after an update |
| `user_message` | yes | `message_id`, `client_msg_id`, `text` | The persisted ID of what I typed, sent as soon as it is saved, so the UI can show it and retry or edit from it |
| `preread` | yes | `odds` (every check), `fired`, `cost_usd` | The decisions result for this message. Feeds the "why" sheet |
| `activity` | no | `label` (for example "Reading", "Looking up TMDB") | Drives the small progress indicator while the agent works |
| `assistant_start` | yes | `message_id` | A reply is beginning |
| `text_delta` | yes | `message_id`, `text` | One chunk of the reply |
| `assistant_end` | yes | `message_id` | The reply is complete |
| `tool_start` | yes | `tool`, `label` | A tool call began; `label` is a friendly string |
| `tool_end` | yes | `tool`, `ok`, `inputs`, `summary`, `sources[]`, `cost_usd` | The call finished. `inputs` and `sources` feed the "why" sheet; `summary` is one line |
| `interaction_request` | yes | `interaction_id`, `kind`, `payload` | The service needs something from me (section 4) |
| `interaction_resolved` | yes | `interaction_id`, `by` (`user` or `server`) | The request was answered or withdrawn; other devices clear it |
| `draft_snapshot` | yes | `version`, `draft` | The whole entry card, after any change. See [`ENTRY_CARD.md`](ENTRY_CARD.md) |
| `saved` | yes | `entry_id`, `version` | The entry was committed. The session closes after this |
| `discarded` | yes | none | The draft was discarded. The session closes after this |
| `ack` | no | `client_msg_id`, `status` (`accepted`, `duplicate`, `rejected`), `reason?` | The reply to a client message. A `duplicate` returns the original outcome |
| `cost_update` | no | `session_total_usd`, `session_covered_usd` | The running total for the session and the part of it a plan's allowance paid for. Always the full totals, never deltas; the UI overwrites. `covered` is part of `total`, never in addition to it |
| `notice` | yes | `level` (`info`, `warn`), `code`, `text` | Something the user should know, such as "the pre-read was unavailable for this message" |
| `error` | yes | `code`, `message`, `retryable` | A failure. `retryable` tells the UI whether to offer Try again |
| `queue_update` | no | `queued` (count) | A message I sent mid-turn is waiting for the current turn to finish |

## 4. Interactions

One mechanism for every question the service asks me. `interaction_request.kind` decides the payload:

| `kind` | When | Payload | Response `value` |
|---|---|---|---|
| `choose_medium` | The medium read is split | `options[]` (for example book, film) | the chosen option |
| `choose_candidate` | After a lookup | `candidates[]` (3 to 5, each with provider, id, title, year, creator, medium, `thumb_url`) and a "none of these". `thumb_url` is a path on this origin (`/api/thumb?provider=…&src=…`), never the provider's own URL: the page's CSP loads images from `'self'` only, so the app fetches the provider's copy and serves it | a candidate id, or `none` |
| `describe` | The Describe it step | `categories[]` (id, label, `covered` when I already mentioned it, `tags[]` of `{value, label, tone}`, `hints[]` of weaker guesses, `suggestions[]` of confident values) | `selected` (a map of category id to tag values), or `skip_all`. Suggestions are circled and count as picked; hints are never pre-selected |
| `question_form` | The single questions that remain | `questions[]` (id, prompt, type, options, optional `hint`), at most three | `answers[]`, with skipped questions marked, or `skip_all` |
| `revisit_choice` | The work is already in the library | the previous entry's summary | `new_entry` or `edit_existing` |
| `same_work_choice` | A looked-up work is probably one already in the library, but not certainly (a near title, a missing year) | `previous` (the work already there: title, year, creator, medium) and `options[]` | `same` or `different`. An unanswered question is not a yes |
| `fill_gap` | A required piece is missing and cannot be parsed (a rating, a few words of review) | `field`, `prompt` | the value |
| `lookup_failed` | A metadata service errored, timed out or found nothing | `service`, `reason`, `can_ask_polaris` | `retry`, `ask_polaris` or `log_without_details` |
| `edit_entry` | The library chat understood a change to an entry, and nothing is written until I confirm it | `entry_id`, `title`, `base_version`, `summary`, and `changes[]` of `{field, label, before, after}` | `confirm` or `cancel`. See section 4a |

`can_ask_polaris` is true only when a Polaris is configured *and* the failed call was not itself a web lookup, so the
card never offers the choice that just failed. `ask_polaris` runs `lookup_web` inside the same turn: what comes back
lands on the card as one unverified source with its pages, and waits for the same accept tap as any other web field.
`log_without_details` builds a manual work, which is editable later and is never marked verified.

The `hint` on a single question is the suggested answer: shown as a tappable hint, **never pre-selected**. A Describe `suggestion` is different: it is circled and counts as picked until I tap it off. `/api/sessions/{id}/answers` replaces those picks while the card is a draft; the old answer rows are kept and marked superseded.

### 4a. The library chat

A general session is a chat about the library rather than a card. It has two tools and no third one:
`search_library` reads, and `edit_entry` proposes. **There is no delete tool and no write tool**: a chat cannot remove
an entry, and it cannot write my words.

`edit_entry` names an entry and the fields it proposes to change, drawn from the closed set in
`internal/domain/edits.go`: the rating, the shelf, the favourite, the format and the date. The body, the verdict and
their spans are not in that set, because my words are mine (rule 1). The service applies the change to a copy of the
entry, refuses it if the result could not have been saved (a finished entry with no rating, an abandoned one with
nothing said), and then asks with an `edit_entry` interaction that carries the diff the card will show. The entry is
written only when I confirm: the revision it replaces is kept, exactly as a typed edit's is.

`base_version` is the entry's `updated_at` when the change was proposed. A confirm that names an older one is refused
with `stale_version` and nothing is written, because the entry changed under the proposal. The confirm's value is
`confirm` or `cancel`; either closes the interaction, and the turn's activity line says what happened.

An interaction stays open until resolved. Drafts never expire, so neither do interactions. If I type a
normal message while one is open, the session bias rule in
[`decisions/policy.yaml`](../config/decisions/policy.yaml) decides whether it answers the interaction or starts
something new.

## 5. Client to server

| Type | Data | Effect |
|---|---|---|
| `message` | `text`, `attachments[]` (media ids), `client_date`, `tz` | A normal chat message; `attachments` are images already uploaded to the session (Phase 3). The date and timezone make "last night" resolve against where I am |
| `interaction_response` | `interaction_id`, `value` | Answers an open interaction; this is the tool result the agent is waiting on. If the turn that asked has already ended (a timeout, a restart, a retry), the answer is still stored and still hers: the next turn reads it from the log and does not ask the same question again |
| `draft_edit` | `base_version`, `set` (field to value map) | Direct edit of the card. Stale `base_version` means `rejected` plus a fresh `draft_snapshot` |
| `accept_unverified` | `base_version`, `fields[]` or `all` | Accept web-derived or manual fields into the canonical work |
| `include_left_out` | `base_version`, `segment_id` | Move a left-out segment into the body |
| `confirm` | `base_version` | The one commit. Rejected if the version is stale, the card does not satisfy section 2 of `ENTRY_CARD.md`, or a `describe`/`question_form` question is still open, or she has answered one and the answer is not on the card yet: saving in either gap would store the card the model built before her answer (`answer_pending`) |
| `retry` | none | Runs the failed turn again for her last message. The message is already stored, so it is not appended a second time. Refused while a turn is in flight |
| `reopen` | `entry_id`, `mode` (`revision` or `new`), `revision` (optional) | Opens a draft of a saved entry, so Edit on a saved card needs no new lookup. `mode: revision` is the ordinary edit and keeps the previous version in the revisions table; `mode: new` is Log again, a fresh card on the same work with nothing filled in. `revision: n` restores that version as the draft, so confirming makes it the newest version and keeps the one it replaced. The session must be active and have no card yet, and the entry must be saved and not deleted |
| `discard` | none | Throw the draft away; the session closes |
| `stop` | none | Cancel the turn in flight |
| `ping` | none | Optional keepalive from the client |

Every message gets an `ack`. A `rejected` ack always says why, and for version conflicts is followed by
the current `draft_snapshot`.

## 6. Ordering, concurrency, resume

- **One turn at a time per session.** A `message` that arrives mid-turn is queued behind it (shown with a
  `queue_update`), one deep. A second one is rejected until the first is taken.
- **Two devices on one session is fine.** Every event goes to both. The draft `version` increments on every
  change, whoever made it. An edit made against an old version is rejected and the editor is sent the
  current snapshot. The first `confirm` wins; the other device then receives `saved`.
- **The card is hers while the turn runs.** Her taps and the agent's writes are the same card's version, so an agent
  write names the card as it is at that moment, not the version the turn read when it started (issue #64). A field she
  set herself is not overwritten: the write is refused and the model is told which field is hers, in words, so it can
  finish the card with what is left. The same tool with the same arguments failing twice in a row is blocked, so a bad
  minute cannot spend the step budget on one doomed call.
- **Offline outbox.** While the socket is down, the client keeps what I type, marked "will send when you are back online", and sends it on reconnect with its original `client_msg_id`, so a message typed in a tunnel is neither lost nor sent twice.
- **Idempotency.** The server remembers each `client_msg_id` for the life of the session. A repeat gets
  `ack: duplicate` carrying the first outcome, and changes nothing.
- **An answer is on the card, not just in the log.** `draft_snapshot`'s card carries `answers_pending`: true while a
  `describe`/`question_form` answer she gave has no matching row on the entry. The agent writes her answers when the tap
  resolves, and again at the end of every turn, whatever the turn managed to do (issue #65), so the flag is a moment
  rather than a state: no ending of a turn can leave Save waiting on something she already answered. The
  snapshot published after the write is what clears it, and a `confirm` in the gap is refused. The
  `interaction_resolved` event carries `answers_pending` too, so a tap that lands after the turn ended still says so,
  and a skip carries none: skipping never holds Save up. `hello`'s draft carries it for a reconnect that has no
  snapshot to replay.
- **An answer outlives the turn that asked.** A turn can end while a card is still waiting, and her tap can arrive
  after it. The answer is stored either way, and the next turn for that session reads the answers already given
  instead of offering the same question again. A question is never answered twice into the card: the first answer
  stands, because answers are never deleted.
- **A tap with no turn is applied on the spot.** The write above normally happens in the turn that asked, so a tap
  whose turn is gone (it ended, or the service restarted while parked on the question) has nobody left to carry it.
  The server fills that gap itself: if no turn is waiting when an `interaction_response` resolves, the answers are
  mapped and stored immediately, with no model and no cost, and a `draft_snapshot` without `answers_pending` follows.
  The same repair runs when a session is opened with an answer still waiting and no turn in flight, before `hello` is
  built, so a draft picked up again cannot be blocked by an answer that is never coming. A turn in flight owns its
  own question and is left alone (issue #65).
- **A turn that stops at the step cap offers the next one.** `step_limit` is a warning with Try again, like a model
  failure (issue #68): her words are kept, the card is as far as the turn got, and a fresh turn reads the card as it is
  now. The cap is one notice and no failed tool row: the call it refused ran nothing, so it is not a step in the
  transcript, and the notice is the one thing she is told.
- **A failure is a sentence.** A tool failure reaches the model, and is what the transcript shows, as plain words with
  no service code in front of it: no `error:` or `blocked:` prefix and no `stale_version`-style name (issue #67).
- **Resume.** On connect with `last_seq=N`, the server sends `hello`, then replays every persisted event
  with `seq > N` in order, then streams live. If it cannot (the log was compacted past N), `hello` says
  `full_state: true` and the client rebuilds from the snapshot in `hello`.
- **Log size.** `text_delta` events are compacted into the final message when a turn ends. The log is for
  resume only; the conversation itself is stored in `sessions.messages_json` and survives.

## 7. How nova's events map

The service translates inside, so the browser sees only section 3.

| Nova | Sepia |
|---|---|
| `text_delta` | `text_delta` |
| `message_start` / `message_end` | `assistant_start` / `assistant_end` |
| `tool_start` / `tool_end` | `tool_start` / `tool_end` (inputs and sources attached) |
| `ask_reviewer`, `media_lookup` results needing a choice | `interaction_request` |
| `usage` | `cost_update` |
| `retry`, `compaction` | `notice` |
| `error` | `error` |
| `thinking_*` | dropped (not shown in v1) |

The pre-read and the fidelity check are not nova events. The service runs them through nova's `decide`
package and emits `preread` itself.

## 8. REST outline

Plain requests, all behind the same origin check. Detailed shapes belong with the code, not here.

- `POST /api/sessions`, `GET /api/sessions/{id}`, `GET /api/sessions?state=active` (the Drafts list),
  `GET /api/sessions?kind=general` (past library chats, newest first)
- `GET /api/entries` (`medium`, `favourite`, `work`, `external_ref`, `sort`, `deleted`, `cursor`, `limit`),
  `GET /api/entries/{id}`, `GET /api/entries/{id}/revisions`, `POST /api/entries/{id}/delete` (soft; plain entry
  view only), `POST /api/entries/{id}/restore` (back in the library, from the Deleted list)
- `GET /api/works/{id}`, `GET /api/search?q=`
- `GET /api/settings`, `PUT /api/settings` (the quick pre-read switch and nothing else yet)
- `POST /api/sessions/{id}/media` (multipart upload, returns a `media_id`), `GET /media/{id}` (Phase 3)
- `GET /covers/{id}` (static), `GET /healthz`, `POST /api/export`
- `GET /api/version`, `POST /api/update/check`, `GET /api/update/available`, `POST /api/update/start`, `GET /api/update/status`, `POST /api/restart`, `GET /api/services` (see [`UPDATE.md`](UPDATE.md))

## 9. Fixture cases to write

- reconnect with `last_seq` mid-reply: no lost or duplicated text;
- reconnect after compaction: `full_state` rebuild matches the live state;
- the same `client_msg_id` sent twice: one effect;
- a stale `base_version` edit: rejected, snapshot returned, no change;
- two clients, concurrent `confirm`: exactly one `saved`;
- a message arriving mid-turn: queued, then processed in order;
- a hostile `Origin` on the upgrade and on a POST: refused;
- the decisions backend unavailable: a `notice`, and the turn still completes.
