# enkeep memory

[Documentation](../README.md) · [Source](../../extensions/enkeep-memory/)

This extension learns about you from what you do in Persona, so that the assistant works more smoothly with you and
understands you better. It keeps six facets, all equally important, and a card for each person you deal with:

| Facet | What it keeps | Where it is used |
| --- | --- | --- |
| How you work with the AI | what you ask of the AI, corrections, how you want reports and questions | the assistant's per-turn instructions (what holds everywhere); agent project context (what holds in a project) |
| How the AI works with machines and tools | approaches, pitfalls and their way round, boundaries, per machine or tool | a look-up skill the assistant loads when it touches that machine or tool; agent project context |
| Your default judgements | at a kind of fork, what you usually choose over what, and why | the per-turn instructions; agent project context; a suggestion when the assistant asks you |
| How you handle kinds of tasks | your way of doing a kind of task, and why | the per-turn instructions (what holds everywhere); agent project context; `enkeep_recall` |
| Your world | facts, who is responsible for what, relations, commitments | `enkeep_recall`; open commitments and a names index in the per-turn instructions; agent project context; the knowledge base |
| You as a person | role, current work, goals, preferences you stated | the per-turn instructions; inbox drafting |
| People you deal with | facts, your own words about them, labelled inferences, commitments either way | people pages (see below); a communication tip for inbox drafting |

Each entry rests on quoted lines a program checks against the original, names the moment the assistant acts
differently because of it, and is counted by how often the kind of situation came up on the days you were active.
You can pin, edit, delete (it is not made again) or mark any entry right or wrong on the plugin page; wrong takes it
out of everything the assistant reads at once.

It is the long-term layer: it reads each day once, the next morning, and keeps what holds over days. What was decided
an hour ago or which task is running is the hub's to bring back after a conversation is compacted, not this
extension's. Which content goes where, and the contract with the hub, are in
[exits](../../extensions/enkeep-memory/docs/exits.md).

## Looking things up and taking a wrong line out

- `enkeep_recall {"query": "…"}`: the assistant or an agent looks up what was curated about a person, a project, a
  system or a kind of task. The per-turn instructions keep only what holds everywhere and names; the rest is here.
  Only counts are kept (calls per day, empty answers), never the query.
- `enkeep_mark_wrong {"ids": [...], "reason": "…"}`: the assistant takes out a line that is plainly not your rule
  (a task prompt or a test prompt taken for your words) without a card on your phone. It is recorded as the
  assistant's, with the reason; mark it right on the plugin page to bring it back.
- Lines Persona typed into an agent session (task prompts, relays), test prompts and pasted material are not taken as
  your words.

## Requirements

- A hub from build `202611121555` on: data-directory instructions, skills, project and inbox context with read-back,
  the read-only assistant memory, question history paging with decision fields, and folded agent work with error
  counts.
- Scopes: `kb.read`, `kb.write`, `models`, `assistant.read`, `agents.read`, `todos.read`, `notify`, `assistant.ask`,
  `assistant.memory.read`. A scope you do not grant is a source the extension goes without; the sources card says so.
- A model for it under Settings › Model configuration. The extension never sees the key. On a hub whose
  `model.complete` takes `models`, each call tries `model_primary` first and, when it fails, `model_long` or
  `model_short` by the call's estimated size (`model_long_above`); `model_route: purpose` keeps every call on the
  purpose's model. `enkeep_rerun_status` shows the calls per model and the fallback rate
  ([model routes](../../extensions/enkeep-memory/docs/model-routes.md)).

## Sources

It reads, through the hub only: your chats with the assistant, other agents' sessions (their text and folded work; a
tool segment is opened only when a sign of friction points at it, such as an error followed by a retry or a
correction), the cards agents raised and how you answered them, to-dos and their decisions, your "about me" notes,
the assistant's memory, and the knowledge base's connected sources (chats, mail, code review, documents, meetings,
recordings). On install it replays up to 90 days of your history (`backfill_days`), oldest first, before it writes
anything for the assistant. A source you do not have is shown as missing on the sources card; nothing fails.

## Privacy boundaries

- Emotion, finance, health and family content is not extracted unless you turn its category on (per category). Even
  then it reaches only your own plugin page and knowledge base, never anything the assistant reads every turn, a
  skill, an agent's context or the inbox.
- Before learning anything about people from chit-chat, each line is attributed to you, to one person of that
  conversation, or to nobody; unattributed lines teach nothing about anyone. Per-source attribution checks on the
  check page can stop a source from teaching people and relations.
- People cards keep facts, your own words, inferences (always labelled, with their basis) and commitments apart.
  Evaluations and inferences never go into a draft sent to someone: the inbox gets only a communication tip, and the
  lines a draft must never repeat. People pages carry all four parts; the hub keeps evaluations and inferences out
  of the conversations that write to other people for you (inbox drafting, the Lark agent, conversations an
  extension opens), so this version needs a hub with that filter. The filter does not cover a conversation reading
  the profile file with its own file tools, an extension's own tools, or a paraphrase.
- Credentials, tokens and connection strings are never extracted.
- Everything stays in your own hub: the extension's data directory and your knowledge base.

## The plugin page

A start card (per facet: what is in use, what is building up, which source is missing), a sources card (read volume,
attribution checks), three skippable first-run questions, the facets and the people cards, switches K1–K20 (per
category, per fork type and per source where they apply), a check page, and whether each exit reached the assistant
(the hub's read-back). A weekly report goes to your devices when something changed.

## Reading days again

After the model was down, or when the extraction prompt changed, past days can be read again with the current
prompt. Ask the assistant (or an Agent) to call `enkeep_rerun` with the first and last day; `enkeep_rerun_status` shows
progress. The days run one at a time in the background, each at most once per prompt version, at most 31 days per
call. The `rerun_range` setting does the same and still works. With `force: true` the days are read again even if
they were already read with the current prompt, for a day that lost a unit to a model error; what was read before is
reused and only the rest calls the model. A unit the model cannot read keeps its day open: the day waits and runs again
from where it stopped, as when the model is away. When the hub holds the model's connection (busy or out of quota) a
call waits for the hold and asks again; a unit still held goes back to the queue, its day stays open, and nothing is
counted as failed. A rerun also reads the agent sessions earlier passes found, though their runtime no longer lists
them, and adds to what the day admitted rather than replace it. On a hub with session history, every pass also lists
the day's archived, finished and offline sessions (scheduled runs left out); `enkeep_rerun_status` names the days,
machines and sources the history could not list in full, or says the hub has none.

## History lane configuration (`history_lane`)

The History Lane is the planned unattended channel for digesting older KB chats (for example
imported message histories from chat sources) in low-peak windows, with its own queue,
watermarks, sub-rate limits and historical-era lifecycle. The landed foundation is **H0** (the `history_lane` configuration block), **H1** (a byte-offset Done index and the
`history/` sidecar storage primitives), **H2** (the discovery, day-fingerprint location and typed de-duplication queue
layer) and **H4** (the epoch lifecycle and settlement decoupling described below). The model-calling executor
(`RunHistory`, which stamps `Evidence.Era` while ingesting queued days), the scheduled night trigger and window
yielding still arrive in H3; nothing in the tick schedule invokes the lane yet, so the block stays inert in
production: `enabled` defaults to `false`, and with it off the `kb.changed` path performs no `history/` disk write and
existing behaviour is unchanged.

The H2 discovery layer (`internal/history`, entry point `RunDiscover`) runs a zero-model
reconciliation round: durable `kb.changed` chats message hints are appended to
`history/dirty.jsonl` only while the lane is enabled and the event source passes
`source_allowed` (a source-less event is recorded and filtered again from KB metadata); one
paged `kb.list kind=chats` pass plans candidates from the merged dirty set, per-chat
watermark changes and a stable FNV hash bucket covering one seventh of chats per night; at
most 400 `kb.get` meta reads are spent per round (overflow defers to the next round), and
each candidate chat walks `kb.day` `prev` links from its last-at day, fingerprinting every
day by line count plus a SHA-256 of normalized line text in `history/dayfp/YYYY-MM.jsonl`
as `unchanged` / `new_day` / `appended`. First boot treats days already covered by a
completed daily `Done` record as fingerprint-only bootstrap (no queue item); uncovered days
are stamped `era=history` when before `history_horizon` (otherwise `current`) and enqueued to
the typed `history/queue.jsonl` envelope with idempotent `(chat, day, fingerprint)`
de-duplication, newest-day-first stable `DequeueBatch`, durable `Ack`/`Skip` events and
atomic compaction. When a newer fingerprint for an already-pending `(chat, day)` is found
(a message appended after the first scan), the older pending item is closed with a durable
`skipped` event of reason `superseded` before the new fingerprint is enqueued, so each
`(chat, day)` has at most one latest pending item and the Shadow queue count aligns 1:1
with the newest discovered day content.

Source filtering is applied twice so the 400-`kb.get` round cap cannot be starved by
hundreds of out-of-scope chats: the list-projected `source` is filtered during planning
(zero RPC), and the authoritative `meta.source` is checked after `kb.get`. Out-of-scope
chats receive a lightweight watermark marker (`source` + `checked_at`, `scanned=false`)
that avoids re-spending `kb.get` on later rounds; opening the source allow-list later makes
those markers re-enter planning.

The round stops gracefully at the `max_bytes_per_night` / `max_days_per_night` budgets. A
truncated chat persists a resume checkpoint in `watermark.json` (`resume_day` plus the
`scan_messages` / `scan_last_at` snapshot) without advancing `messages` / `last_at`; the
next round continues the `prev` chain from the next unread day, so even a chat with more
than 60 days of messages converges over fixed-budget rounds (the regression test runs
2+2+1 day scans with `max_days_per_night=2`). The resume checkpoint is honored
unconditionally so an active long chat finishes its older chain instead of restarting at
the newest window every night; if the newest meta moved while that old chain was being
resumed, the completed old snapshot is watermarked as `scanned` and the new top segment is
picked up on the next round (the dirty hint stays unconsumed until then). A chat watermark
advances to `scanned=true` against the current meta only after its whole chain is scanned
and its fingerprints and queue items are durable, so a budget truncation or crash never
skips older days.
`DiscoverReport` exposes every counter (scanned chats, dirty hits, source skips,
new/appended/bootstrap/superseded/enqueued days, bytes read, truncation, repaired dayfp
logs and pending queue depth), which is what the `shadow=true` observation run reconciles
against the KB day files.

## Historical epoch lifecycle (H4)

H4 decouples historical evidence from the real-time settlement and exit paths. It is a
pure lifecycle contract: the H3 executor will stamp each ingested evidence row with
`era: "history"` when its day is strictly before `history_horizon` (and `era: "current"`
otherwise); evidence written before H4 has no `era` field and is treated as current, so
every existing `state.json` stays compatible with no migration.

The canonical predicates live in `internal/entry` and are shared by `curate`, `export`,
`portrait`, `people` and `store`:

- `Evidence.Era` (`"history"` / `"current"`, `omitempty`; empty means current) and
  `EvidenceEraWeight`: historical rows count `0.5`, current/legacy rows count `1.0`.
- `entry.HistoryOnly(e)`: true when the entry has evidence, **all** of it is
  `era=history`, and the entry has no user wake signal — not pinned, not `SelfReport` /
  `FromOnboarding`, not a user-confirmed Seed, and no manual user `right` verdict.
- `entry.IsEraClosed(e)`: `HistoryOnly(e)`, or an entry carrying the `era_closed` flag
  without any real-time evidence, pin or user `right` confirmation. Any such wake signal
  makes the predicate false and settlement removes the flag automatically.
- `entry.FlagEraClosed = "era_closed"` is maintained by both settlement paths (hot and
  streaming): a history-only entry is sealed with the flag even when its status is already
  Candidate; a woken entry loses the flag and rejoins normal promotion.

Settlement (`curate.Settle`) applies these rules under every clock and shortcut:

- **Cap and zero questions.** Every `HistoryOnly` entry — Clock A guardrails, Clock B
  declarations, Clock C ephemeral items, `oneShot`, `SelfFact`, `PersonFact` and `durable`
  actions alike — settles to `Candidate` with an `era_closed` reason and `ask=false`. It
  never receives `asked_dormant`, so the weekly report never asks whether an old fact still
  holds; the weekly ask list also filters `IsEraClosed` entries defensively.
- **Mixed evidence.** An entry with both real-time and historical evidence follows the
  original promotion rules; historical occurrences contribute `currentFor + 0.5*historyFor`
  to the `StableK` comparison, and the `stableMinDays=2` gate counts only days with at least
  one full-weight (real-time) occurrence. Counter-example windows and `Resettle` use the same
  tally path.
- **Active days.** `noteActiveDays` (hot and streaming cold scans) merges only real-time
  appearance days into `State.ActiveDays`; days contributed solely by `era=history` evidence
  are skipped, so `ActiveDays`/`quietDays` measure only the user's live active days.
- **Commitments and proposals.** `CommitmentsDue` ignores `IsEraClosed` commitments, so old
  promises never enter due/overdue lists or the `possibly_overdue` flags; the weekly
  `pin_fact` proposal path skips sealed world entries.
- **Six-face admission** (`curate.HistoryEntryAdmitted`, for the H3 executor): pure-history
  evidence must not create `interaction` (①) or `tools` (②) entries; `judgement`/`workflow`
  (③④) may only become capped candidates or 0.5-weight corroboration; `world` (⑤) facts get
  a time anchor (`ValidFrom` / earliest evidence day, e.g. `as of YYYY-MM`) and never enter
  standing; `people` (⑤′) cards remain the main historical value on the private dual channel
  with per-line and card-level `historical` markers; `persona` (⑥) history is retained in
  the built portrait with a `historical` marker for a past-experience timeline but is
  excluded from `Portrait.ExportView`, `StandingCoreClaims`/`StandingGuardrails` and the
  deterministic bio, so old roles or addresses cannot overwrite current identity fields.
- **Exits and Band 0.** `export.Usable` — the shared gate for every compiled exit A–E and the
  resident memory slots — rejects `IsEraClosed` entries, and `entry.Band0ExclusionReason`
  returns `era_closed` for the Band 0 hot slots. The standing compile difference for
  `era_closed` is therefore zero; on-demand entity dossiers and person cards still show the
  past material.
- **Focus Roster.** `entry.Contact` gains an optional `history_ties` subset. `people.ObserveEra`
  attributes historical dealings there (the total `ties`/`score` keep the full relationship
  value for cards and the intersection list). Focus ranking uses an era-weighted deal score
  (history ties × 0.5) and a primary recency tier (recent live / stale live / pure
  historical), so contacts with large imported message volumes cannot displace the 25 recent
  active Focus contacts; `FocusRoster` and `RefreshFocusTiers` share one comparator.
- **Cold tier.** `store.ColdHotReason` sends an untouched `IsEraClosed` entry straight to the
  cold tier (reason `era_closed` in `SelectCold`/`SelectColdStreaming`) even with durable
  signals or a recent `Last`; pinned, edited, verdict-marked or otherwise user-owned entries
  keep the existing hot precedence.

The H4 regression suite (`internal/entry/era_test.go` and `era_h4_test.go` in `curate`,
`export`, `portrait`, `people`, `store`) uses synthetic English fixtures and asserts all
eight §7 acceptance metrics: zero Stable among all-history settlements, wake-and-promote,
the 0.5 weight, ActiveDays isolation, zero historical commitment due/overdue, zero
era_closed lines in compiled exits, portrait/people protection and markers with Top-25
recency ordering, and direct cold placement with user-touch exceptions.

The settings form exposes one nested `history_lane` object (also accepted as the raw
`history_lane` JSON configuration):

| Key | Default | Meaning and validation |
| --- | --- | --- |
| `enabled` | `false` | Master switch for the H2 dirty-hint recording and the wired `RunDiscover` entry. The automatic night schedule and the model executor (H3) are not wired yet, so enabling today only activates the event-side dirty set and any explicit discovery invocation; it never changes the daily path. |
| `shadow` | `true` | Shadow mode: discover, reconcile and enqueue only — no model calls and no memory writes. Run it for the observation period and compare queued `(chat, day)` counts with the KB day files before turning shadow off. |
| `sources` | `[]` | KB chats source ids the lane covers (for example `lark`, `openwechat`); empty or `["*"]` covers every chats source. Matching is case-insensitive; duplicates are de-duplicated. There is no separate chat-group allow list: group participation is decided upstream by the KB selection/archive configuration. |
| `history_horizon` | `""` | Epoch boundary day `YYYY-MM-DD`; evidence dated strictly before it is historical era, and the boundary day itself is the first day of the current real-time period. Empty means no boundary. The extension ships no personal date; each deployment sets its own real-time-data start. Malformed dates are refused at config parse. |
| `windows` | `["00:30-02:45", "13:00-17:00"]` | Local low-peak windows as `HH:MM-HH:MM` with end after start (same-day ranges; at most 8). The lane starts only inside a window. An explicit empty list means no automatic window; malformed windows are refused. |
| `max_concurrency` | `2` | Lane model-call concurrency sub-limit; clamped to `1..4` (the process-wide cap is 4). |
| `max_rpm` | `8` | Lane calls-per-minute sub-limit; clamped to `1..20` (the process-wide cap is 20). |
| `max_calls_per_night` | `800` | Per-night model-call budget; `0` = unlimited; clamped to `0..10000`. |
| `max_bytes_per_night` | `31457280` (30 MiB) | Per-night KB text read budget in bytes; `0` = unlimited; clamped to `0..1 GiB`. |
| `max_days_per_night` | `60` | Per-night `(chat, day)` budget; `0` = unlimited; clamped to `0..1000`. |

Numeric out-of-range values are clamped to the safe bounds above; malformed dates, windows and
source ids make `ParseConfig` reject the configuration (the hub shows the error instead of
starting the lane with a wrong schedule). The H1 Done index keeps the existing
`done-index.jsonl` format and builds a key-to-byte-offset index automatically on first use, so
no migration is needed; the `history/` directory holds the lane sidecars (`dirty.jsonl`,
typed `queue.jsonl`, `watermark.json`, monthly `dayfp/` fingerprints, monthly raw archives
and cold digest-key logs) and never grows `state.json`.

## Development

See the extension's [README](../../extensions/enkeep-memory/README.md) for the offline replay and acceptance tools.
