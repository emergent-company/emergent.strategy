# Design: verification of the working copy

## Context

The change model is signal, AIM, working copy, gate, version. The working-copy
change gives the branch and the merge; the inbox gives the issue. This change
is the CI on the branch. The shape is taken from `opencode-harness`, where it
runs on code today, so that what is learned in one applies in the other.

## Decisions

### D1. One durable workflow, model work only inside steps

`verify_working_copy` is a DBOS workflow keyed by instance. Rules, the same
four the harness states as requirements:

- no model call in the workflow body, only inside a step;
- retries have one owner, the durable layer; a step does not retry a model
  call on its own except the executor's schema-correction attempts;
- a step carries references (artifact keys, mutation ids), not content;
- a step is safe to re-run: it reads state and returns a result; signals are
  upserted by (origin, expert, skill, target, mutation id).

It starts when a convergence run on the working copy ends, and on
`run_verification`. A newer start for the same instance cancels an older run
that has not finished.

### D2. Profile as one config artifact

`artifact_type = 'verification_config'`, same pattern as `aim_trigger_config`:

```yaml
gates: [schema, relationships, no_critical_signals]
experts:
  - id: contradiction
    status: advisory        # advisory | blocking
    mode: prompt            # prompt | agent
    model_class: high-reasoning
    skills: [strategy-contradicts-assertion, strategy-contradicts-boundary]
consensus: unanimous
max_rounds: 3
```

No artifact: this default. Experts and their skills come from the instance's
installed pack, so the standard pack carries the standard council.

### D3. Gates are the checks that already exist

`schema` is `validate_artifact` on each pending payload. `relationships` is
the relationship validator on the projected state, limited to findings that
involve a pending artifact. `no_critical_signals` reads the inbox. Nothing new
is written; they are called in a fixed order and their results recorded.

### D4. An expert is skills run for a verdict

The skill executor gains a verdict mode: same context assembly and schema
correction, output schema is the verdict envelope, nothing is staged. One
expert runs its skills concurrently (at most four) and merges the findings;
experts run concurrently.

`prompt` mode: context is assembled for the expert (the pending change, the
committed version of the same artifact, and the artifacts related to it).
`agent` mode: a bounded tool loop with a read-only allowlist (search,
neighbors, get artifact), at most 20 tool calls, and a retrieval trail kept
for the citation check. Ship `prompt` first; `agent` is task 4.

### D5. Citation check is code

A finding of severity `critical` or `warning` must carry `key` (an artifact)
and `quote`. The server normalises whitespace and checks that the quote occurs
in the committed or projected payload of that artifact (in `agent` mode: or in
the retrieval trail). If not, the finding is kept with `unfounded: true` and
severity `info`, and does not count against consensus.

### D6. Findings become signals tied to a state

Signal origin `council`, type `finding`, `target_key` the pending artifact,
metadata: expert, skill, rule, quote, cited key, mutation id, round. Status
`active` for a blocking expert, `info` severity for an advisory one. When the
pending change is replaced, its `council` signals are resolved as `stale`.
An approving verdict writes no signal; the run record holds it.

### D7. Rounds

A round is one verification of one working copy state. If it ends in
"changes requested" and at least one finding targets a pending change whose
origin is `aim` or `ripple`, AIM revises that change with the finding as
context and the next round runs. Changes with origin `author` are never
revised automatically. Ripple iterations and council rounds draw on one
counter per working copy state; at `max_rounds` the workflow ends and the
working copy waits for a person.

### D8. Promotion

`describe_batch` on the working copy returns the last verification: gate
results, verdicts, whether it covers the current state. Promotion is refused
when a gate failed or when no verification covers the current state.
With open blocking findings, promotion requires `override_reason`, recorded
on the version.

### D9. Measuring an expert

`advisory` to `blocking` is a config change, made after a measurement with
the method the harness uses: planted defects and clean controls, two arms
(with and without retrieved context), reported as counts. The fixture set for
the contradiction expert is ported from the harness and uses the Emergent
instance and synthetic data only.

## Risks / Trade-offs

- **Cost.** Every change to the working copy can start a run. Mitigation:
  start only after convergence, cancel superseded runs, skip experts whose
  inputs (pending changes and their neighbors) did not change since their
  last verdict.
- **Same model writes and judges.** When AIM drafted the change, an expert on
  the same model shares its blind spots. The config can name a different
  model class per expert; the run record states both models.
- **Two councils to keep alike.** The pattern is shared, the code is not.
  The verdict envelope is already a cross-repo contract; skills move to
  canonical.

## Open Questions

- Should a failed verification after `max_rounds` notify the approver, or only
  show in the inbox?
