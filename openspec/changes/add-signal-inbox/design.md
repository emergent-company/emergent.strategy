# Design: signal inbox

## Context

`route-changes-through-working-copy` gives every change one path: working
copy, checks, promotion by the approver. This change gives every *reason* for
a change one place: the inbox. Together: signal, AIM, working copy, gate,
version.

## Decisions

### D1. Extend `ripple_signals`; do not add a table

The table already has what a signal needs: type, severity, status, source and
target artifact, description, suggestion, metadata, resolving batch. It gains
`origin TEXT NOT NULL DEFAULT 'ripple'` and `external_ref TEXT` (the source's
own id for a reading, used to drop duplicates). `signal_type` keeps the six
ripple types and gains `finding` (watchdog), `evidence`, `due` (time), `edit`
and `reading` (configured source). The table keeps its name: renaming it would
touch every query for no gain.

Alternative considered: a read model over the five existing stores. Rejected:
five lifecycles would remain, and edits and readings would still need a home.

### D2. Evidence and time stay what they are; they also raise a signal

An evidence item remains an artifact. Ingesting one raises a signal of type
`evidence` whose `source_key` is the item and whose `target_key` is its first
linked artifact (or empty). Marking the item processed resolves the signal.
The time trigger raises one `due` signal when the assessment interval has
passed, and not again until an assessment is committed.

### D3. Watchdog findings are recorded on the heartbeat pass

The heartbeat already visits every active instance. It runs the watchdog and
upserts one `finding` signal per (finding kind, artifact). A finding that is
gone on a later pass resolves its signal. Stale and orphan findings that
ripple already reports for the same artifact are not duplicated: ripple's
signal wins.

### D4. An edit signal with content is staged immediately

`raise_signal` with `content` stages that content into the working copy
(origin `author`) and records the signal as `planned` with the pending
change's mutation id in metadata. Every existing write tool does the same
implicitly: staging records an `edit` signal, with the batch description
when one was given. So the strict path costs a person nothing extra, and AIM and the
approver can see why each pending change exists.

`raise_signal` without content records an `active` signal for AIM.

### D5. Source config is one artifact

`artifact_type = 'signal_source_config'`, same pattern as
`aim_trigger_config`. Per source: `name`, `kind` (free text, for example
`kpi`, `survey`, `incident`), `concerns` (artifact keys), and optional
`severity_rules`: an ordered list of `{field, op, value, severity}` applied to
the reading's payload. No rule: every reading is `info`. Built-in origins can
be switched off per instance in the same artifact.

`ingest_signal` takes `source`, `payload` (free object), optional `summary`,
`observed_at` and `external_ref`. A reading from a source that is not
configured is refused. The same `external_ref` from the same source updates
the existing signal instead of adding one.

### D6. One trigger evaluation, two outcomes

`CheckTrigger` reads the inbox once. Full cycle: as today (count of `critical`
signals newer than the last assessment, count of open `evidence` signals, a
`due` signal), through a cycle proposal. Thresholds stay in
`aim_trigger_config`.

Small change: for an `active` signal with a `target_key` and severity
`warning` or higher, when no cycle is proposed or running, AIM runs the
`adapt-strategy` skill, limited to that artifact (a new parameter), with the
signal as context, and
stages the result into the working copy (origin `aim`). The signal becomes
`planned`. At most one small change per artifact at a time. Instances can turn
this off in `aim_trigger_config`; then such signals wait for the next cycle.

### D7. `planned`, and closing on promotion

Status set: `active`, `acknowledged`, `planned`, `resolved`, `dismissed`.
A signal is `planned` while a pending change in the working copy, or a running
cycle, carries its id. Promotion resolves it; discarding the change or the
cycle returns it to `active`. This replaces "auto-resolve on `commit_batch`"
by target artifact for signals that are tied to a change; ripple signals that
are tied to none keep resolving by target, as specified in
`route-changes-through-working-copy` D5.

## Risks / Trade-offs

- **Noise.** Every staged edit creates a signal. They are born `planned`, so
  they do not count toward triggers and the inbox's default view shows only
  `active`.
- **Small changes pile up in the working copy.** The stale-working-copy
  warning from the working-copy change covers this.

## Migration Plan

1. Add the columns; ship the inbox read path (no behavior change).
2. Watchdog, evidence and time raise signals; trigger reads the inbox.
3. `raise_signal`, `ingest_signal`, source config.
4. Small-change path (needs the working copy).
5. Drop `heartbeat_signals` and its tool.

Steps 1 to 3 do not depend on the working copy and can ship first; in step 3,
content on `raise_signal` is accepted only once the working copy exists.

## Open Questions

- Should a source be able to authenticate with its own token, limited to
  `ingest_signal`? The scoped-token change (`add-scoped-readonly-mcp-access`)
  may cover it.
