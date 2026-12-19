# Tasks: Push the Memory projection as source changesets

## 0. Before coding

- [ ] 0.1 Confirm with the Memory team (emergent.memory#1701): the provider type
      for a push-only source; that a changeset never adopts a keyed object
      without a contribution; whether 500 items per call is the intended limit
      for a full re-ingest.
- [ ] 0.2 Confirm `adopt-memory-source-authority` tasks 1.2–1.4 have landed;
      otherwise implement them first.

## 1. Memory client

- [ ] 1.1 Add `ApplyChangeset`, `CreateSource` and `ListSourceOutcomes` to
      `internal/memory`, with request and response types matching Memory's API.
- [ ] 1.2 Add `memtest` doubles that record changesets and return configurable
      per-item outcomes, including `refused`.

## 2. Source and write mode

- [ ] 2.1 Migration: `memory_source` (single row: Memory project, source id)
      and `memory_write_mode` on instances (`upsert` default, `changeset`).
- [ ] 2.2 Create the source on first use and store its id (D1).

## 3. Ingest

- [ ] 3.1 Build changeset batches from the projection: objects, then
      relationships, then withdrawals, at most 500 per category, one generation
      per ingest (D2, D3).
- [ ] 3.2 Resolve relationship endpoints by `_ref` within a call or by UUIDs
      returned by earlier calls.
- [ ] 3.3 Treat `created`, `updated` and `skipped` as success; fail the ingest
      on `refused` or error, keep the manifest and the dirty flag, and log the
      owning source (D4).
- [ ] 3.4 Replace `DeleteObject` with withdrawals in GC, `sweep.go` and
      `purge.go` for changeset-mode instances; keep `DeleteObject` for legacy
      objects (D5).
- [ ] 3.5 Keep the upsert path behind `memory_write_mode = upsert`.

## 4. Migration and reads

- [ ] 4.1 Add a per-instance switch: purge legacy objects, run a full
      changeset ingest, run the projection self-check (D6). Expose it as an
      admin command.
- [ ] 4.2 Switch one instance, verify, then the rest.
- [ ] 4.3 After all instances have switched, require `owner_source_id` in
      `domain/semantic/scope.go` and remove the upsert path and the mode column
      (D7).
- [ ] 4.4 Set the source's `write_policy` to `exclusive` with no extra write
      principals (D8).

## 5. Tests

- [ ] 5.1 An ingest in changeset mode produces only source-owned objects
      (integration test against a local Memory, `task dev-up-full`).
- [ ] 5.2 A projection over 500 objects is split into ordered batches sharing
      one generation.
- [ ] 5.3 Re-ingest without changes creates no new versions.
- [ ] 5.4 A refused item fails the ingest and keeps the previous manifest.
      Mutation-check: ignoring `refused` makes this test fail.
- [ ] 5.5 A removed artifact is withdrawn, not deleted.
- [ ] 5.6 Switching an instance leaves exactly one object per manifest key.
- [ ] 5.7 Reads during the switch fail closed with `ErrGraphNotReady`.
- [ ] 5.8 With `exclusive`, a plain PATCH of a strategy object is refused with
      `409 source_owned` and the next ingest is unaffected.

## 6. Documentation

- [ ] 6.1 Update "Memory isolation model" in `apps/strategy-server/AGENTS.md`.
- [ ] 6.2 Mark row 3 of `adopt-memory-source-authority` D7 as handled by this
      change.
