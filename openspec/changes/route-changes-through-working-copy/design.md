# Design: Every strategy change goes through a working copy and one approval

## Context

Two kinds of state exist for an instance today, and this change gives each a
clear owner:

| State | What it is today | Who may change it |
|---|---|---|
| Implemented strategy | Committed mutations, derived into `strategy_artifacts` and `strategy_relationships`. Read by every read tool, agents, the Memory projection, the GitHub export | The approver, by promoting the working copy |
| Working copy (new) | One staged batch per instance, `batch_metadata.kind = working_copy` | Everyone and everything, by staging: people, agents, AIM steps, ripple, maintenance, imports |

Verified substrate:

| Piece | Where | Use in this change |
|---|---|---|
| `strategy.Service.Stage` | `domain/strategy/service.go:351` | Stages into the working copy; extended with replace-in-batch and base revision |
| `strategy.Service.commitBatch` | `domain/strategy/service.go:407` | Promotion; gains a base-revision check for working copies |
| `strategy.Service.CommitAuto` | `domain/strategy/service.go:483` | Removed; ripple is its only caller |
| `AlignPortfolio`, consistency check | `domain/strategy/align.go:76`, `domain/strategy/consistency.go` | Stage instead of commit |
| AIM step bodies | `domain/aim/workflow.go:152-160` | Stage into the working copy, read the projected state |
| `RunConvergenceLoop` | `domain/ripple/convergence.go:52` | Gains a state view and a working-copy writer |
| `AnalyzeCoherence`, `ComputeEquilibrium` | `domain/ripple/` | Read through a state view instead of the database directly |
| `ResolveByTarget` | `domain/ripple/service.go:237` | Unchanged; resolves signals when the working copy is committed |
| Draft review page, pending-review inbox | `internal/handler/handler_aim_agent.go:149`, `loadPipelineReviewItems` | Show the working copy like any staged batch, plus origin per change |
| Staged reads | `strategy-core` Append-Only Mutation Ledger | Staged mutations never affect current-state reads; this is what keeps the implemented strategy fixed |

## Goals

- No content produced by the convergence loop becomes part of the implemented
  strategy without a person committing it. No tier is exempt.
- Ripple keeps correcting automatically, inside the working copy.
- A person promoting the working copy can see what ripple changed and why.
- The model maps onto `decide-strategy-source-of-truth` (workspace and
  release) without rework.

## Decisions

### D1. The working copy is a staged batch with a marker, not a new table

The working copy is an ordinary staged batch whose mutations carry
`batch_metadata.kind = "working_copy"`. `strategy.Service` gets
`WorkingCopy(ctx, instanceID) (batchID uuid.UUID, ok bool, err error)` and
`EnsureWorkingCopy(ctx, instanceID) (uuid.UUID, error)`; the second creates
the batch id on first use. At most one open working copy per instance is
enforced by a partial unique index on `(instance_id)` over staged mutations
with that marker, or by a transaction-level advisory lock on the instance in
`EnsureWorkingCopy` if the index does not fit the ledger's shape.

**Why:** staging already gives the property the principle needs (staged rows
never reach current-state reads), and every review surface already works on
`batch_id`. A new table would duplicate the ledger.

**Rejected: one batch per convergence run** (the previous version of this
change). Each run would leave a separate batch to review, and ripple could
never build on its own earlier fixes, because those fixes would not be part
of any state it reads.

### D2. Stage with replace: one pending change per artifact in the working copy

When a mutation is staged into the working copy for an artifact that already
has a staged mutation there, the earlier one is marked `discarded` with
`batch_metadata.superseded_by` pointing at the new one, in the same
transaction. The working copy then always holds at most one pending change
per artifact, which is what a reviewer expects to see and what the projected
state needs.

Each working-copy mutation records `base_mutation_id`: the committed mutation
of that artifact it was derived from (nil for a new artifact).

### D3. Ripple reads a state view

Analysis entry points (`AnalyzeCoherence`,
`ComputeEquilibrium`, `captureAnchorTexts`) take a `StateView` instead of
reading `strategy_artifacts` and `strategy_relationships` directly:

- `CommittedView`: today's queries, unchanged.
- `ProjectedView(workingCopyBatchID)`: committed rows, with each working-copy
  mutation laid over its artifact. Index rows for the overlaid artifacts are
  derived in memory with the same code `deriveIndexIn` uses
  (`domain/strategy/service.go:597`), so the projection and a later commit
  agree.

The convergence loop picks the view from its trigger: a promotion uses
`CommittedView` for sensing; a change to the working copy uses
`ProjectedView`.

**Semantic analysis.** Memory holds a projection of committed state only.
Until it can hold the projected state, semantic analysis on a working copy
runs against committed state, and its signals are capped at `gated`. That
keeps the score-based `autonomous` tier away from anything it cannot see.

### D4. Where ripple writes

`ConvergenceServices.CommitAutoFn` is replaced by `StageFixFn(ctx,
instanceID, artifactKey, artifactType, payload, signalID)`, which calls
`EnsureWorkingCopy` and stages with replace. `batch_metadata` carries
`{kind: working_copy, origin: {kind: ripple, signal_id, authority_tier}}`,
matching the origin shape in `decide-strategy-source-of-truth` D6.
`CreatedBy` is nil for ripple-staged mutations, so a ripple fix is never
attributed to whoever made the triggering commit.

After a promotion, sensing uses committed state, fixes go to a new working
copy, and the loop runs one more sensing pass on the projected state so its
damping checks see the fixes it just made.

### D5. Signals stay active until promotion

`resolveAutonomousSignal` no longer calls `ResolveSignal` after writing a fix.
The signal gets `working_copy_batch_id` in its metadata and stays `active`.
When the working copy is committed, the post-commit pipeline's
`ResolveByTarget` resolves it, as it resolves any signal on commit. If the
working copy is discarded, the signal stays `active`, which is the true
state.

### D6. Promotion

Committing the working copy runs the normal `commitBatch`, with two additions:

1. **Base check.** For each working-copy mutation whose `base_mutation_id` is
   no longer the latest committed mutation for that artifact, the commit is
   refused with a list of the stale artifacts. "Refresh working copy" (MCP and
   web) re-stages each stale artifact on the current committed revision: a
   person's change is kept and flagged for re-review, and a ripple fix is
   dropped and its signal re-sensed.
2. **Version.** After a successful commit, a version is published with
   `source='working_copy'`, the equilibrium score of the projected state that
   was committed, and a summary of the ripple fixes it contains.

`publish_version` keeps working as a named snapshot of committed state. The
AIM cycle's snapshot step changes (D9).

### D7. No version without a person

`VersionPublisher` and equilibrium-triggered auto-publish are removed from
the convergence loop. Every version comes from a person's action. The
`source='convergence'` value stays readable for versions already stored.

### D8. Every write path stages into the working copy

`strategy.Service.Stage` resolves the working copy itself: callers no longer
choose a batch. The `BatchID` parameter stays for one release as an alias
that must be nil or the working copy. Origin is recorded in the D6 shape of
`decide-strategy-source-of-truth`: kind `author` (person or agent), `aim`
(run id, step), `ripple` (signal id, tier), `maintenance` (check name),
`import` (commit sha) or `restore` (version id).

`AlignPortfolio` and the consistency check's two correcting sub-checks stage
and compare against the projected state, so a correction already waiting in
the working copy is not staged again every heartbeat.

### D9. AIM steps read the projected state

Step bodies in `domain/aim/workflow.go` read through the same `StateView` as
ripple, set to the projected view. A gate records approve or reject for the
step and no longer commits a batch. Reject ends the cycle and leaves the
working copy as it is; the reviewer decides whether to discard it.
`snapshot_cycle` becomes `request_promotion`: it marks the working copy ready
and notifies the approver. This resolves the mid-cycle half-update, and it is
what `fix-aim-cycle-wiring` gap 3 asked for.

### D10. One approver role, checked at promotion

Promotion and discard of the working copy check that the actor holds the
instance's approver role (`internal/authz`). If none is assigned, workspace
owners hold it. An agent token carries the role only when minted by an
approver with that scope. Staging needs no role beyond write access. Nothing
else is gated: no per-artifact rules, no second reviewer.

## Risks / Trade-offs

| Risk | Mitigation |
|---|---|
| A working copy left open for weeks drifts from committed state | D6 base check on promotion; watchdog reports working copies older than a configured age (default 14 days) |
| Ripple keeps rewriting the same artifact in the working copy | Existing damping (max iterations, change budget, anchor drift, emergency brake) still bounds each run; D2 keeps one pending change per artifact |
| In-memory index derivation for the projected view disagrees with commit-time derivation | Both use `deriveIndexIn`; a test compares the projected view of a working copy with committed state after promoting it |
| Reviewers see a large working copy | The review lists each change with its origin and signal, ripple's changes grouped separately from people's |
| Semantic analysis on a working copy is weaker until Memory holds the projected state | Signals from it are capped at `gated`, so they can only ask, never write |

## Migration Plan

1. State view: introduce `StateView`, move ripple analysis onto
   `CommittedView` with no behavior change; tests stay green.
2. Working copy in `strategy.Service`: marker, `EnsureWorkingCopy`, stage with
   replace, `base_mutation_id`, base check on commit.
3. Convergence: `StageFixFn` instead of `CommitAutoFn`; remove the premature
   `ResolveSignal`; remove `VersionPublisher`; remove `CommitAuto`.
4. Projected view and the convergence trigger on working-copy staging.
5. Promotion: version publish, refresh, MCP and web review surfaces.
6. Documentation corrections.

5a. AIM steps and maintenance stage into the working copy (D8, D9).
5b. Write tools resolve the working copy; `commit_batch` is promotion only;
    approver check (D8, D10).

Steps 1 to 3 plus the `align_portfolio` and consistency-check part of 5a stop
every automatic write and can ship as their own PR.

## Open Questions

1. **Memory and the projected state.** Can the Memory projection carry a
   working-copy overlay so semantic signals see it? Raise with the Memory
   team under `adopt-memory-source-authority`.
2. **Small-change latency.** A one-line edit now needs a promotion. If that
   is too slow in practice, the answer is a faster review surface, not a
   second path.
