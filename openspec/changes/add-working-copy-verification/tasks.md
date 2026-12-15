# Tasks

Needs the working copy (`route-changes-through-working-copy` sections 1, 2, 6)
and the inbox store (`add-signal-inbox` section 1).

## 1. Gates

- [ ] 1.1 `domain/verify`: profile loading with default; `verification_config`.
- [ ] 1.2 Test first: a pending artifact that fails schema validation fails the
      `schema` gate and no expert runs.
- [ ] 1.3 The three gates on the projected state; results recorded.
- [ ] 1.4 `verify_working_copy` workflow; starts after convergence; a newer
      start cancels an older run. Restart test: a killed run resumes without
      repeating finished steps.

## 2. Council in prompt mode

- [ ] 2.1 `epf-canonical`: add `strategy-contradicts-assertion` and
      `strategy-contradicts-boundary` (from `opencode-harness`), release,
      sync embedded.
- [ ] 2.2 Verdict mode in the skill executor: verdict schema out, nothing staged.
- [ ] 2.3 Test first: a finding whose quote is not in the cited artifact is
      marked unfounded and does not count.
- [ ] 2.4 Experts and skills run concurrently with a bound; verdicts merged;
      consensus.
- [ ] 2.5 Findings as `council` signals with mutation id; stale on replace.

## 3. Rounds and promotion

- [ ] 3.1 Test first: a change with origin `author` is never revised; one with
      origin `aim` is, and the loop stops at `max_rounds`.
- [ ] 3.2 Shared round budget with ripple.
- [ ] 3.3 Promotion: refused on failed gate or uncovered state; override reason
      recorded. `get_verification`, `run_verification`; promotion page.

## 4. Measure, then agent mode

- [ ] 4.1 Port the contradiction fixtures; measure the `prompt` expert, two
      arms; record counts under `openspec/changes/add-working-copy-verification/evaluations/`.
- [ ] 4.2 Decide `advisory` or `blocking` for the default profile on 4.1.
- [ ] 4.3 `agent` mode behind one interface: bounded loop, allowlist, cap,
      retrieval trail. Measure ADK against the hand-rolled loop on the same
      fixtures and pick one; record it in `decide-authoring-agent-runtime`.

## 5. Finish

- [ ] 5.1 `task selfmodel:generate`; `apps/strategy-server/AGENTS.md`;
      `openspec/AGENT_RUNTIME_PATTERN.md` status table and the shared
      gate/council pattern.
- [ ] 5.2 `go test ./...`, `task lint`,
      `openspec validate add-working-copy-verification --strict`.
