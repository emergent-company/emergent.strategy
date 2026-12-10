# Change: Ripple corrects the working copy, never the implemented strategy

## Why

**The principle (Nikolai, 2026-12-10).** An implemented strategy must never
change automatically. Changing it is always a human act: a person commits the
new version. Ripple's job is different. While someone works on a new version,
ripple keeps that *working copy* coherent and corrects it partly automatically.
The AIM cycle already follows this rule: it drafts an assessment report and a
calibration memo, and every step waits for a person to commit it.

**Ripple breaks the rule today.** The convergence loop runs inside every
`commit_batch` (`internal/pipeline/postcommit.go:212`). When an LLM provider
is configured, `cmd_serve.go:314` always wires in `NewLLMResolver`. For every
signal classified `autonomous`, `resolveAutonomousSignal`
(`domain/ripple/convergence.go:223-299`) lets the LLM write new content for
the downstream artifact and commits it at once through
`strategy.Service.CommitAuto` (`domain/strategy/service.go:483`), with
`status='committed'`. There is no staging and no human step. Today committed
state *is* the implemented strategy: every read tool, every agent, the Memory
projection and the GitHub export read it. The loop can then also publish a
version on its own when it reaches equilibrium (`VersionPublisher`).

Two things make this worse than a process gap:

- **The `autonomous` tier cannot tell a typo from a reversal.** The tier comes
  from a similarity score (Memory search relevance, or word overlap without
  Memory; `domain/ripple/authority.go`). "We will support enterprise SSO in
  Q3" and "We will not support enterprise SSO in Q3" score as near-identical.
  `Info`-severity semantic signals map straight to `autonomous`
  (`convergence.go:476-505`), and that severity comes from the same score.
- **The only safety net trusts the generator.** The change budget compares
  against `result.Distance`, a number the resolver's own LLM call reports
  about its own output (`llm_resolver.go`).

**The previous version of this change went the wrong way.** It made ripple
stage every fix for review, one batch per convergence run. That keeps the
implemented strategy safe, but it also removes the automatic correction the
principle asks for: every fix needs a person, and nothing is ever corrected
by itself, not even inside the working copy. This rewrite keeps the safety
and keeps the automation, by giving ripple a place it is allowed to write.

**This matches the architecture decision.** `decide-strategy-source-of-truth`
(`decision.md` D1, D4, D6) already separates the *workspace* (edits not yet
released) from the *released version* the runtime runs, and lists ripple
fixes as proposals that enter the workspace. Its follow-up
`adopt-git-release-model` will build the full workspace/release split with a
git-backed release. This change does not wait for that. It introduces the
working copy that ripple writes to now, on the mutation ledger the server
already has, in a form that maps onto the workspace when the release model
lands.

## What Changes

1. **A working copy per instance.** Each instance has at most one open
   *working copy*: a staged batch marked as such in `batch_metadata`
   (`kind: working_copy`). It holds the next version in progress. It is
   created when first needed and stays open across convergence runs until a
   person commits or discards it. Staged mutations never affect current-state
   reads (`strategy-core`, Append-Only Mutation Ledger), so the implemented
   strategy is untouched while the working copy changes.

2. **Ripple writes only to the working copy.** For an `autonomous`-tier
   signal, the resolver's fix is staged into the working copy without asking
   anyone. A later fix to the same artifact in the same working copy replaces
   the earlier one. `gated` and `escalated` signals are unchanged: they wait
   for a person. Nothing the convergence loop produces is ever committed by
   the loop. `CommitAuto` loses its only caller and is removed.

3. **Ripple runs on the working copy while it is edited.** Staging into the
   working copy (by a person, an agent or ripple itself) triggers a
   convergence run against the *projected* state: committed state with the
   working copy laid over it. Signals found there are tagged with the working
   copy, and fixes go back into it, inside the existing damping limits. This
   is the "partly automatic correction" of a version in progress. Structural
   analysis runs on the projected state from the start. Semantic analysis
   needs Memory to hold the projected state; until it does, semantic signals
   on a working copy are computed against committed state and are never
   classified `autonomous`.

4. **After a commit, ripple only proposes.** A person can still commit an
   ordinary batch directly. The convergence loop that follows reads committed
   state and may find downstream misalignments, but its fixes go into the
   working copy (opening one if none is open), never into committed state.

5. **Promotion is the only way in, and it is manual.** Committing the working
   copy (`commit_batch` on its batch, or "Commit working copy" in the web UI)
   makes it the implemented strategy and publishes a version with
   `source='working_copy'`. Before committing, the review shows each change in
   the working copy with its origin: the person or agent who staged it, or the
   ripple signal that produced it. If an artifact in the working copy was
   staged against a committed revision that has since changed, the commit is
   refused for that artifact until the working copy is refreshed.

6. **The loop never publishes versions.** Equilibrium-triggered versioning
   (`VersionPublisher`) is removed. A version is published by a person's
   action: promoting the working copy, `publish_version`, or the AIM cycle's
   snapshot step. The equilibrium score of the state at that moment is still
   recorded in the version's metadata.

## Non-Goals

- **Not the git release model.** The released version as a git commit, the
  release gate and the pinned runtime version are `adopt-git-release-model`.
  When it lands, the working copy is the workspace and promotion is the
  release; the rule in this change ("ripple never writes the implemented
  strategy") does not change.
- **Not a meaning-based classifier.** Replacing the similarity score with an
  LLM or rule-based classifier is a worthwhile follow-up. With this change, a
  wrong `autonomous` classification can only reach the working copy, where a
  person sees it before promotion, so the classifier stops being a safety
  boundary.
- **Not changing the AIM cycle.** The AIM cycle keeps its own staged batches
  and human gates. Whether its adapt steps should write into the working copy
  is an open question in `design.md`.
- **Not several working copies per instance.** One is enough for the way
  instances are run today. Parallel drafts are a later question.

## Impact

- Affected specs: `strategy-ripple` (MODIFIED: Convergence Loop, Damping,
  Autonomous Commit Path, Equilibrium-Triggered Versioning; ADDED: Working
  Copy).
- Affected code: `domain/ripple/convergence.go` (staging into the working
  copy, projected-state analysis, removal of `VersionPublisher` and the
  premature `ResolveSignal`), `domain/ripple/` analysis entry points (accept a
  state view), `domain/strategy/service.go` (working-copy lookup, stage with
  replace, base-revision check on commit, removal of `CommitAuto`),
  `internal/pipeline/postcommit.go` (wiring), the MCP and web review surfaces
  for the working copy.
- No migration: the working copy is a staged batch identified through the
  existing `batch_metadata` column.
- Documentation: `docs/UNIFIED_AGENT_ARCHITECTURE.md:250-252` ("the agent
  never commits") gets a note that ripple's autonomous tier was a live
  counterexample until this change; `apps/strategy-server/AGENTS.md` is
  corrected on how ripple resolves signals; `decide-strategy-source-of-truth`
  §6 alignment map lists this change.
