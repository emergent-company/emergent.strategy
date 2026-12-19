# Change: Push the Memory projection as source changesets

Follow-up to `adopt-memory-source-authority` (design D7, row 3, and task 7.2).
Builds on `fence-memory-graph-per-instance`. Tracking on the Memory side:
emergent.memory#25 (RFC), #20 (atomic changeset apply), #152 (source grants),
#154 (per-record outcomes) and #1701 (source-owned objects read-only to other
writers).

## Why

strategy-server is the system of record for strategy data, and the Memory graph
is a derived projection of it. Ingest writes that projection with plain
`BulkUpsertObjects`, `UpsertRelationship` and `DeleteObject`
(`domain/ingest/service.go`). Memory therefore records every strategy object as
`data_class = synthesized`: as far as Memory knows, Memory owns it.

The Memory slices that `adopt-memory-source-authority` D7 was waiting for have
shipped: a source registry with credential grants, atomic changeset apply
(`POST /api/graph/changesets`), and per-record outcomes
(`GET /api/graph/sources/:id/outcomes`). Writing through them makes Memory
record strategy-server as the owner of its objects (`data_class = source`,
`owner_source_id`), refuse writes from other sources, and tell strategy-server
what became of each record. It is also the precondition for #1701, which would
make source-owned objects read-only to users, agents and extraction.

## What Changes

- **Registered source.** strategy-server holds one Memory source per deployment
  and Memory project, as `adopt-memory-source-authority` D2a decided, and writes
  with a credential granted to it.
- **Changeset writes.** Ingest sends objects, relationships and removals as
  changesets from that source instead of upserts and deletes. Each record
  carries `external_id` (the scoped Memory key), `external_revision` and
  `external_revision_seq`.
- **Outcomes gate the commit.** Ingest reads the per-item outcome of every
  changeset. A refused or failed item fails the ingest; the manifest is not
  swapped and the instance stays dirty, as with a failed upsert today.
- **Withdrawals replace deletes.** Objects and relationships that fall out of
  the manifest, and everything of a purged instance, are withdrawn through the
  source rather than deleted.
- **Migration without duplicates.** A changeset does not adopt an object that
  was written earlier with plain upsert. Each instance is purged and re-ingested
  once when it switches, behind a per-instance write mode.
- **Reads unchanged.** The fence's single read path (`domain/semantic/scope.go`)
  keeps its label, `instance_id` and manifest checks. Requiring
  `owner_source_id` is added only after every instance has switched.

## Impact

- Affected specs: `strategy-semantic` (added requirements).
- Affected code: `internal/memory` (changeset, source and outcome calls;
  `memtest` doubles), `domain/ingest` (`service.go` write path and GC,
  `sweep.go`, `purge.go`), a small migration (source id, per-instance write
  mode), `apps/strategy-server/AGENTS.md` (isolation model).
- Depends on: `adopt-memory-source-authority` tasks 1.2–1.4 (canonical payload
  hash, `source_revision` and `revision_seq` in the manifest). If those have not
  landed, this change implements them first.
- Memory: no Memory change is required. Open questions for the Memory team are
  listed in the design and in emergent.memory#1701.
- Out of scope: retiring the manifest (it stays the commit point because a
  large instance needs several changesets); lineage-based anchoring and
  adoption feedback (D7 rows 4 and 5); `epf-cli`, which keeps its own Memory
  project and is never pointed at strategy-server's.
