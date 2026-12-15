# Change: Gates and a council check the working copy, inside strategy-server

## Why

**Decided (Nikolai, 2026-12-15).**

1. We commit to gates plus a council as the control on AI-driven work,
   strategy included. A workflow needs a degree of determinism, or AI-driven
   development does not become efficient.
2. It is native to strategy-server. `opencode-harness` is the reference for
   the pattern and for how to measure it, not the thing that runs it.

**What is there today** (main, 2026-12-15).

- strategy-server checks a change with schema validation and with ripple.
  Ripple measures similarity; it cannot tell a typo from a reversed meaning.
  Nothing judges what a change *says*.
- `opencode-harness` has the pattern, working: deterministic gates first, then
  experts that each return a verdict with citations, unanimous consensus, at
  most three rounds, every verdict logged (`.factory/verify.yaml`,
  `internal/runtime/council.go`). It has a `strategy` profile whose expert
  asks one question, "does this edit contradict what the instance already
  asserts elsewhere", and blocks only when it can name and quote the
  contradicted artifact. Measured there: a planted contradiction caught 35/40
  with context retrieved from strategy-server against 0/40 without, 0/20 false
  positives. It only works on files in the instance's own repository.
- The two skills that make up that expert live in each harness-using
  repository. They are strategy knowledge and belong with the other EPF
  skills in `epf-canonical`.

What gives the determinism is not that experts answer the same every time.
It is the frame: a fixed order, mechanical checks first, narrow questions that
must cite, a bound on rounds, and a log.

## What Changes

1. **Verification of the working copy.** When the working copy changes and
   ripple has settled, one durable workflow checks it: gates, then the
   council. It reads the projected state and writes nothing to the strategy.

2. **Gates first.** Schema validation of every pending artifact, relationship
   validation, and no open `critical` ripple signal on a pending artifact.
   A failed gate skips the council and blocks promotion.

3. **A council of experts.** An expert is a model, a mode and a set of narrow
   skills, each skill one question. Experts run side by side. Each returns a
   verdict in the existing verdict envelope (`internal/verdict`): approve or
   request changes, with findings.

4. **A finding must cite.** A blocking finding names an artifact and quotes
   it. The server checks that the quote is in that artifact; a finding whose
   citation does not hold is downgraded and marked unfounded.

5. **A verdict is a signal for one state.** Each finding becomes a signal with
   origin `council`, tied to the pending change it concerns and to that
   change's mutation id. Replacing the change makes the signal stale.

6. **Bounded rounds.** When the council requests changes, AIM may revise its
   own pending changes and verification runs again, at most three rounds per
   working copy state. After that it waits for a person. Ripple's iteration
   cap and this one are the same budget.

7. **The approver sees the result and decides.** Promotion shows gates and
   verdicts. A failed gate blocks. A council request for changes does not
   block the approver, who may promote with a recorded reason.

8. **An expert earns the right to block.** A new expert is `advisory`: its
   findings are `info` signals. It becomes `blocking` by configuration, after
   it has been measured. The first expert is the contradiction expert, with
   its two skills moved to `epf-canonical`.

## Non-Goals

- **Running `opencode-harness` against the working copy.**
- **Rules per instance ("postures") and rules for when a person is required
  beyond the approver.** Likely next; the harness baseline shows the shape.
- **Choosing the agent runtime.** An expert in `agent` mode needs a bounded
  tool loop; whether that is ADK or the hand-rolled loop is decided by a
  measurement in the tasks, behind one interface.
- **Judging whether the strategy is wise or complete.** The first expert
  answers one question.

## Impact

- Affected specs: `strategy-verification` (new: Working Copy Verification,
  Council Verdicts, Experts, Verification Bounds).
- Affected code: new `domain/verify` (profile, gates, council, citation
  check), `internal/aimdbos` or a sibling (the workflow), `domain/skillexec`
  (run a skill for a verdict instead of mutations), `domain/ripple` (shared
  round budget), `internal/mcpserver` (`get_verification`, `run_verification`),
  `internal/ui` (verdicts on the promotion page). `epf-canonical`: two skills.
- No new table: runs go in the skill run ledger, findings are signals, the
  profile is one config artifact.
- Depends on `route-changes-through-working-copy` (working copy, projected
  state, promotion) and `add-signal-inbox` (signal origin, `planned`).
