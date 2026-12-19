# Design: Push the Memory projection as source changesets

## Context

Ingest today (`domain/ingest/service.go`, `ingestLocked`) builds the projection
of an instance, writes objects with `BulkUpsertObjects` (8 concurrent calls) and
relationships with `UpsertRelationship`, swaps the manifest
(`memory_projection`) in one transaction, then garbage-collects what fell out of
it with `DeleteObject`. `sweep.go` removes orphans and `purge.go` removes a
deleted instance. The fence (`fence-memory-graph-per-instance`) makes reads
fail closed on anything outside the instance's label, `instance_id` and
manifest.

Memory's changeset API (`apps/server/domain/graph/changeset.go` in
emergent.memory) accepts up to 500 objects, 500 relationships and 500
withdrawals per call from one `source_id`, applies them atomically, stamps
objects `data_class = source` with `owner_source_id`, refuses items whose head
is owned by another source unless the caller holds a grant, skips items whose
`external_revision_seq` is not newer than the stored one, and records an
outcome per item.

## Decisions

### D1 — One source per deployment and Memory project

As `adopt-memory-source-authority` D2a decided: instances are already
separated by the fence's key prefix, labels and manifest, so one source is
enough. The source id is stored in a single-row table (`memory_source`) and the
source is created on first use with strategy-server's Memory credential, which
gives that credential the exact grant Memory mints for a source's creator.

Open question for the Memory team: which provider type a push-only source uses.
`domain/sources/entity.go` lists only pull connectors (GitHub, GitHub App,
Drive, Gmail, Trale, web).

### D2 — Record identity and revision

| Changeset field | Value |
|---|---|
| `source_id` | D1 |
| `objects[].external_id` | The scoped Memory key from `domain/ingest/keys.go` (also sent as `key`). |
| `objects[].external_revision` | `source_revision` from the manifest (`adopt-memory-source-authority` D1). |
| `objects[].external_revision_seq` | `revision_seq` from the manifest. |
| `relationships[].external_id` | The relationship tuple key the manifest already stores. |
| `relationships[]` endpoints | `src_ref`/`dst_ref` when both objects are in the same call, otherwise the object UUIDs returned by earlier calls of the same ingest. |
| labels and properties | Unchanged, so the fence's read checks keep working. |

No provenance goes into object properties, as before.

### D3 — Batching and order

A full ingest of a large instance exceeds 500 items, so it is split into
several changesets that share one `generation`. Order: all object batches,
then relationship batches, then withdrawals. Several calls are not atomic
together, so the manifest swap stays the commit point: it happens only after
every call has succeeded. A partial ingest leaves extra objects that the next
successful ingest withdraws, which is how GC already behaves.

### D4 — Outcomes gate the commit

`created`, `updated` and `skipped` (revision not newer) are success. `refused`
(another source owns the head) or any error fails the ingest: the manifest is
not swapped, `memory_dirty_since` is kept, and the heartbeat retries. A refusal
is logged with the owning source id, because it means another writer has
claimed an object under strategy-server's key.

### D5 — Withdrawals replace deletes

GC, `sweep.go` and `purge.go` withdraw through the source instead of calling
`DeleteObject` for records strategy-server pushed as a source. During
migration, objects written by the old upsert path have no contribution and are
still removed with `DeleteObject`.

### D6 — Migration per instance

`applyChangesetObject` looks up the source's existing contribution by
`external_id` and creates a new object when there is none. It does not match an
object written earlier with plain upsert by key, so switching an instance in
place would either collide on the key or duplicate it. Each instance therefore
switches once:

1. Set the instance's `memory_write_mode` to `changeset` (default `upsert`).
2. Purge its legacy objects with the existing purge path.
3. Run a full ingest through changesets.
4. Verify with the projection self-check (`verify.go`) that every manifest key
   resolves to a source-owned object.

Reads fail closed while step 3 runs (`ErrGraphNotReady`), which is the same
window a never-ingested instance has today. When every instance is on
`changeset`, the upsert path and the mode column are removed.

To confirm with the Memory team: that a changeset item never adopts a
keyed object without a contribution, and whether they would prefer an explicit
"claim by key" operation for migrations.

### D7 — Reads

`scope.go` is unchanged during rollout. After it, the scoped read helper also
requires `owner_source_id` to equal the deployment's source, which makes an
object another writer created under a strategy key invisible even if it carries
the right label.

### D8 — Exclusive write policy (emergent.memory#1701)

Memory shipped #1701 in v0.112.0 (#1702, #1749): a source has
`write_policy` `shared` (default) or `exclusive`, plus an allowlist of write
principals (`kb.source_write_principals`). Under `exclusive`, any write to a
source-owned object that is not from the owning source or a listed principal
is refused with `409 source_owned`. Status and assignee are never gated.

Once every instance writes through changesets, the deployment's source is set
to `exclusive` with an empty principal list. Memory then refuses user, agent
and extraction edits of strategy objects, and Memory's enrichment arrives as
separate objects that `adopt-memory-source-authority` D6 already reads as
synthesis. Nothing earlier in this change depends on it.

## Alternatives considered

- **One source per instance.** Memory would then enforce isolation between
  instances too. Rejected for now with D2a's reasoning (the fence already
  isolates, and it adds a source row and grant per instance); revisit if #1701
  makes per-source policy matter per instance.
- **Wait for a multi-call atomic generation in Memory and retire the
  manifest.** Not available today; the manifest swap already gives the
  all-or-nothing visibility we need.
- **Switch in place without purging.** Would rely on Memory adopting keyed
  objects without a contribution, which the current code does not do.

## Risks

| Risk | Mitigation |
|---|---|
| Duplicate or colliding objects during the switch | D6: purge, then re-ingest, per instance, behind a flag. |
| An ingest stops between calls | D3: the manifest swaps only after all calls succeed; the next ingest withdraws leftovers. |
| The changeset API changes | Per-instance flag with upsert as fallback until rollout is complete. |
| Another writer claims a strategy key | D4 fails the ingest and logs the owner; D7 hides such objects from reads. |
