# Tasks

Order follows the migration plan in `design.md`. Sections 1 to 3 do not need
the working copy.

## 1. Inbox store

- [ ] 1.1 Migration: `origin` and `external_ref` on `ripple_signals`; status
      `planned` allowed.
- [ ] 1.2 Test first: `list_signals` filters by origin and returns signals of
      every origin sorted by severity.
- [ ] 1.3 Signal store and tools accept origin; default view is `active`.

## 2. Existing reasons raise signals

- [ ] 2.1 Test first: ingesting an evidence item raises one `evidence` signal;
      marking it processed resolves it.
- [ ] 2.2 Test first: a watchdog finding is recorded once across two heartbeat
      passes and resolved when it is gone.
- [ ] 2.3 `due` signal from the time trigger.
- [ ] 2.4 `CheckTrigger` reads the inbox once; existing trigger tests pass.
- [ ] 2.5 Backfill: one `evidence` signal per unprocessed evidence item.

## 3. Raised and ingested signals

- [ ] 3.1 `signal_source_config` artifact: load, defaults, validation.
- [ ] 3.2 Test first: `ingest_signal` refuses an unconfigured source, applies
      severity rules in order, and updates on a repeated `external_ref`.
- [ ] 3.3 `raise_signal` without content.
- [ ] 3.4 Inbox page in the web UI: one list, filter by origin and status.

## 4. Edits and small changes (needs the working copy)

- [ ] 4.1 Test first: `raise_signal` with content stages into the working copy
      and the signal is `planned` with the mutation id.
- [ ] 4.2 Staging through any write tool records an `edit` signal.
- [ ] 4.3 Test first: promotion resolves the signals its changes carry;
      discarding a change returns its signal to `active`.
- [ ] 4.4 Small-change path in the heartbeat, off switch in
      `aim_trigger_config`, one per artifact.

## 5. Cleanup

- [ ] 5.1 Drop `heartbeat_signals` and `list_heartbeat_signals`; cycle proposal
      shows the trigger.
- [ ] 5.2 `task selfmodel:generate`; update `apps/strategy-server/AGENTS.md`.
- [ ] 5.3 `go test ./...`, `task lint`, `openspec validate add-signal-inbox --strict`.
