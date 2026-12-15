# Change: Every strategy change goes through a working copy and one approval

## Why

**The principles (Nikolai, 2026-12-10 to 12-12).**

1. An implemented strategy never changes automatically.
2. The first version follows a strict, git-inspired regime: every change goes
   through a branch and a pull request. Here that is one *working copy* per
   instance and one *approver* per instance.
3. Ripple keeps the working copy coherent and corrects it partly
   automatically, the way CI and an autofix bot act on a PR branch.
4. Keep it light: no more formality than this needs.

**What the server does today** (`apps/strategy-server`, main, 2026-12-12).
Committed state is the implemented strategy: every read tool, agent, the
Memory projection and the GitHub export read it. Six paths write to it, and
four of them need no person:

| Path | Where | Human step |
|---|---|---|
| Write tools, then `commit_batch` | `domain/strategy/service.go:351,397` | Whoever staged can commit; no approver |
| AIM cycle steps | `domain/aim/workflow.go:152-160` | A gate per step; each step commits separately |
| AIM `align_portfolio` | `domain/aim/workflow.go:344`, `domain/strategy/align.go:76` | None |
| Ripple `autonomous` fixes | `domain/ripple/convergence.go:264`, `domain/strategy/service.go:483` | None; LLM-written content |
| Heartbeat consistency check | `domain/strategy/consistency.go` (alignment drift, missing definitions) | None; runs every 5 minutes |
| Ripple version publish at equilibrium | `domain/ripple/convergence.go:170` | None |

Two more things follow from having no working copy. An AIM cycle commits
step by step, so the implemented strategy is half-updated mid-cycle and a
discarded cycle leaves its earlier steps in place. And open batches do not
know about each other: the last commit wins.

The `autonomous` tier makes the ripple path the sharpest problem: it is chosen
by a similarity score (`domain/ripple/authority.go`) that cannot tell a typo
from a reversed meaning, and the change budget trusts a distance the
resolver's LLM reports about its own output.

## What Changes

1. **One working copy per instance.** A staged batch marked
   `kind: working_copy` holds the next version. Staged mutations never affect
   current-state reads, so the implemented strategy stays fixed while it
   changes. One pending change per artifact; each records its origin and the
   committed revision it was based on.

2. **Everything stages into it.** Write tools and web edits, every AIM step
   (including `align_portfolio`), ripple's `autonomous` fixes, the
   consistency check's corrections, and imports or restores into an instance
   that already has content. `CommitAuto` is removed.

3. **Ripple is the check on the working copy.** A change to the working copy
   triggers the convergence loop on the *projected* state (committed state
   with the working copy laid over it). `autonomous` fixes go back into the
   working copy without asking; `gated` and `escalated` signals wait for a
   person. The loop commits nothing and publishes nothing.

4. **AIM steps build on each other in the working copy.** A step reads the
   projected state, so it sees the drafts before it. A step's gate decides
   whether the cycle goes on. The last step asks the approver to promote.

5. **Promotion is the only commit, and it takes the approver.**
   `commit_batch` works only on the working copy and only for an actor with
   the instance's approver role (default: the workspace owners). It is
   refused for artifacts whose committed revision changed since they were
   staged, until the working copy is refreshed. Promotion publishes the
   version and records the approver.

## Non-Goals

- **The git release model** (released version as a git commit, release gate,
  pinned runtime, structural merge with GitHub): `adopt-git-release-model`,
  named in `decide-strategy-source-of-truth`. This change maps onto it: the
  working copy is the workspace and promotion is the release.
- **One signal inbox, with edits as signals.** A separate change.
- **Several working copies, or approval rules per artifact type.** One of
  each is enough for now.
- **A meaning-based classifier for ripple tiers.** With this change a wrong
  `autonomous` call can only reach the working copy.

## Impact

- Affected specs: `strategy-core` (ADDED: Working Copy, Single Change Path,
  Approver), `strategy-ripple` (MODIFIED: Convergence Loop, Damping,
  Autonomous Commit Path, Equilibrium-Triggered Versioning), `strategy-web`
  (MODIFIED: Deterministic Portfolio Alignment, Periodic Instance Consistency
  Check).
- Affected code: `domain/strategy` (working copy, stage with replace, base
  check, approver check, `CommitAuto` removed, `align.go`, `consistency.go`),
  `domain/ripple` (state view, staging, no publisher), `domain/aim` and
  `internal/aimdbos` (steps stage and read projected state; final step),
  `domain/version` and `domain/sync` (restore and import stage),
  `internal/mcpserver` and `internal/handler` (commit and review surfaces).
- No migration: the working copy uses the existing `batch_metadata` column.
  The approver role is one new role value on instance membership.
- **Breaking for agents:** `commit_batch` on a batch an agent staged itself
  is refused unless the agent acts for the approver. Tool descriptions and
  `self-model.json` change accordingly.
- Renamed from `fix-ripple-autonomous-autocommit`; the scope grew from ripple
  to every write path.
