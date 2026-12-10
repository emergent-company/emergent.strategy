# Tasks: Ripple corrects the working copy, never the implemented strategy

Record the test baseline before starting: `go test ./...` from
`apps/strategy-server` with Postgres up.

Sections 1 to 3 close the safety gap on their own and can ship as one PR.
Sections 4 to 6 add the automatic correction while a version is edited.

## 1. State view (no behavior change)

- [ ] 1.1 Introduce `StateView` in `domain/ripple` with `CommittedView`
      wrapping today's queries.
- [ ] 1.2 Move `AnalyzeCoherence`,
      `ComputeEquilibrium` and `captureAnchorTexts` onto `StateView`.
- [ ] 1.3 Existing ripple tests pass unchanged.

## 2. Working copy in the strategy service

- [ ] 2.1 Test first: staging two mutations for the same artifact into the
      working copy leaves one staged and the earlier one `discarded` with
      `superseded_by`.
- [ ] 2.2 `WorkingCopy` and `EnsureWorkingCopy`; at most one open working copy
      per instance (test with two concurrent callers).
- [ ] 2.3 Stage with replace and `base_mutation_id` in `batch_metadata`.
- [ ] 2.4 Test first: committing a working copy whose artifact has a newer
      committed revision than its `base_mutation_id` is refused and names the
      artifact. Mutation-check: remove the check and see the test fail.
- [ ] 2.5 Base check in `commitBatch` for working-copy batches.

## 3. Ripple never commits

- [ ] 3.1 Test first: a convergence run with a resolver and an
      `autonomous`-tier signal leaves committed state unchanged and stages
      the fix in the working copy with `origin.kind = ripple`, the signal id
      and nil `CreatedBy`. Mutation-check: route the fix back through
      `CommitAuto` and see the test fail.
- [ ] 3.2 Replace `CommitAutoFn` with `StageFixFn`; wire it in
      `internal/pipeline/postcommit.go`.
- [ ] 3.3 Remove the `ResolveSignal` call after a fix
      (`convergence.go:279`); the signal stays `active` with
      `working_copy_batch_id`.
- [ ] 3.4 Test: committing the working copy resolves the signal through
      `ResolveByTarget`; discarding it leaves the signal `active`.
- [ ] 3.5 Remove `VersionPublisher` and equilibrium auto-publish. Test: no
      convergence run publishes a version, whatever its outcome.
- [ ] 3.6 Remove `CommitAuto` and its tests.
- [ ] 3.7 Damping tests still pass; the change budget now counts staged fixes.

## 4. Ripple on the working copy

- [ ] 4.1 `ProjectedView`: committed rows with working-copy mutations laid
      over them, index rows derived in memory through `deriveIndexIn`.
- [ ] 4.2 Test: the projected view of a working copy equals committed state
      after the working copy is promoted (artifacts and relationships).
- [ ] 4.3 Trigger a convergence run on the projected view when a mutation is
      staged into the working copy (debounced per instance).
- [ ] 4.4 Cap semantic signals computed for a working copy at `gated` while
      Memory holds committed state only. Test it.
- [ ] 4.5 After an ordinary commit, run one sensing pass on the projected view
      once fixes have been staged, so damping sees them.

## 5. Promotion and review

- [ ] 5.1 Publish a version with `source='working_copy'`, the projected
      equilibrium score and a summary of ripple fixes when the working copy is
      committed.
- [ ] 5.2 "Refresh working copy" (MCP tool and web action) for stale
      artifacts: keep a person's change and flag it, drop a ripple fix and
      re-sense its signal.
- [ ] 5.3 MCP: `get_working_copy` (changes with origin and signal), and
      `commit_batch` / `discard_batch` work on it as on any batch. Run
      `task selfmodel:generate` and commit `self-model.json`.
- [ ] 5.4 Web: the dashboard shows the open working copy; the draft-review
      page lists each change with its origin, ripple fixes grouped apart from
      people's, and a "Commit working copy" action.
- [ ] 5.5 Watchdog: report working copies older than the configured age
      (default 14 days).

## 6. Documentation

- [ ] 6.1 `docs/UNIFIED_AGENT_ARCHITECTURE.md:250-252`: note that ripple's
      autonomous tier was a live counterexample to "the agent never commits"
      until this change.
- [ ] 6.2 `apps/strategy-server/AGENTS.md`: describe the working copy and that
      ripple stages into it; correct the "Server-orchestrated (future, web
      UI)" and "Auto-resolvable" wording.
- [ ] 6.3 `decide-strategy-source-of-truth` §6: add this change to the
      alignment map (D4, D6).

## 7. Verify

- [ ] 7.1 `go test ./...` against the baseline.
- [ ] 7.2 `task lint`: 0 issues.
- [ ] 7.3 By hand: commit an edit that causes a downstream `autonomous`
      signal; committed state is unchanged, the fix is in the working copy;
      edit the working copy and see ripple correct it; commit the working
      copy; the signal resolves and one version is published.
