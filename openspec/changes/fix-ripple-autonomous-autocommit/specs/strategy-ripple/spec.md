## ADDED Requirements

### Requirement: Working Copy

The system SHALL keep at most one open working copy per strategy instance: a
staged batch, marked `kind: working_copy` in `batch_metadata`, that holds the
next version in progress. The working copy SHALL NOT affect current-state
reads. It becomes part of the implemented strategy only when a person commits
it.

#### Scenario: Working copy is created on first use

- **WHEN** a mutation is staged into the working copy of an instance that has
  no open working copy
- **THEN** a new working copy batch is created for that instance
- **AND** a second concurrent request for the same instance uses the same
  batch, not a new one

#### Scenario: One pending change per artifact

- **WHEN** a mutation is staged into the working copy for an artifact that
  already has a staged mutation there
- **THEN** the earlier mutation is marked `discarded` with `superseded_by`
  set to the new mutation
- **AND** the working copy holds one staged mutation for that artifact

#### Scenario: Implemented strategy is unchanged while the working copy changes

- **WHEN** any read tool, agent, Memory projection or GitHub export reads an
  instance that has an open working copy
- **THEN** it receives committed state only

#### Scenario: Promoting the working copy

- **WHEN** a person commits the working copy
- **THEN** its mutations become committed state
- **AND** a version is published with `source='working_copy'`, the
  equilibrium score of the committed state, and a summary of the ripple fixes
  it contained

#### Scenario: Stale working copy is refused

- **WHEN** a person commits a working copy in which an artifact's mutation
  was staged against a committed revision that is no longer the latest
- **THEN** the commit is refused and the response lists each stale artifact
- **AND** refreshing the working copy re-stages a person's change on the
  latest revision and flags it for review, and drops a ripple fix and
  re-senses its signal

#### Scenario: Review shows origin

- **WHEN** a person reviews the working copy
- **THEN** each change shows its origin: the person or agent who staged it,
  or the ripple signal and authority tier that produced it
- **AND** ripple's changes are listed apart from people's changes

---

## MODIFIED Requirements

### Requirement: Convergence Loop

The system SHALL run a convergence loop after every `commit_batch` and after
every change to an instance's working copy. The loop iteratively detects
misalignments and, for autonomous-tier signals, stages fixes into the working
copy, until equilibrium is reached or damping limits are hit. The loop SHALL
NOT commit anything.

#### Scenario: Detection-only mode (agent-orchestrated)

- **WHEN** the convergence loop runs without a `SignalResolver`
- **THEN** it detects signals, classifies authority tiers, computes equilibrium,
  and returns the result without modifying any artifacts
- **AND** the `convergence_summary` in the commit response tells the agent
  what needs attention

#### Scenario: Resolution mode (server-orchestrated)

- **WHEN** the convergence loop runs with a `SignalResolver`
- **THEN** it calls the resolver for each autonomous-tier signal and stages
  each resulting fix into the instance's working copy
- **AND** it tracks cumulative change distance for damping and re-senses
- **AND** committed state is not modified by this process

#### Scenario: Sensing after a commit

- **WHEN** the loop runs after a commit of a batch that is not the working copy
- **THEN** it senses on committed state
- **AND** any fixes it produces are staged into the working copy, opening one
  if none is open

#### Scenario: Sensing on the working copy

- **WHEN** the loop runs after a change to the working copy
- **THEN** it senses on the projected state: committed state with the working
  copy's mutations laid over it, with index rows derived by the same code
  that derives them on commit
- **AND** fixes it produces are staged back into the working copy

#### Scenario: Semantic signals on a working copy

- **WHEN** semantic analysis runs for a working copy while the Memory
  projection holds committed state only
- **THEN** its signals are classified no higher than `gated`
- **AND** no resolver fix is produced for them automatically

#### Scenario: Signal authority classification

- **WHEN** the loop classifies signals for the resolver
- **THEN** structural signals (orphan, staleness, clustering) at warning or
  info severity are classified as `autonomous`
- **AND** semantic signals (drift, tension, propagation) use severity-based
  escalation: info → autonomous, warning → gated, critical → escalated

#### Scenario: Signal deduplication

- **WHEN** the loop creates new signals
- **THEN** it checks for existing active signals with the same (source_key,
  target_key, signal_type) and skips duplicates
- **AND** this prevents signal accumulation across iterations

#### Scenario: Signals with a staged fix remain active

- **WHEN** a fix for an autonomous-tier signal is staged into the working copy
- **THEN** the signal's status remains `active` and its metadata names the
  working copy
- **AND** it is resolved only when a person commits the working copy, by the
  same post-commit resolution that resolves any other signal on commit
- **AND** if the working copy is discarded, the signal remains `active`

### Requirement: Damping

The system SHALL limit how much the convergence loop changes the working copy
in one run through four damping layers.

#### Scenario: Max iteration depth

- **WHEN** the loop reaches the configured maximum iterations (default 5)
- **THEN** it stops with `damping_reason: max_iterations`

#### Scenario: Change budget

- **WHEN** the cumulative semantic distance of fixes staged in this run
  exceeds the configured budget (default 0.50)
- **THEN** subsequent fixes are skipped and the loop stops with
  `damping_reason: change_budget_exceeded`

#### Scenario: Anchor drift

- **WHEN** the North Star or strategy formula content in the sensed state
  drifts beyond the configured limit (default 0.10) from its pre-cycle state
- **THEN** the loop stops with `damping_reason: anchor_drift`

#### Scenario: Emergency brake

- **WHEN** the active signal count increases for 2 consecutive iterations
- **THEN** the loop stops with `damping_reason: emergency_brake`

### Requirement: Autonomous Commit Path

The system SHALL stage fixes for autonomous-tier signals into the instance's
working copy and SHALL NOT commit them. No authority tier lets loop output
reach the implemented strategy without a person committing it. The name and
the `ripple_auto` source value are kept for continuity.

#### Scenario: Tier decides only the working copy

- **WHEN** a signal is classified `autonomous` from its similarity score
- **THEN** that classification lets ripple change the working copy without
  asking
- **AND** it never changes committed state

#### Scenario: Auto-commit a fix

- **WHEN** the resolver generates a fix for an autonomous-tier signal and
  damping checks pass
- **THEN** the fix is staged into the working copy with `source='ripple_auto'`
  and `batch_metadata.origin` holding kind `ripple`, the signal id and the
  authority tier
- **AND** the mutation has no `created_by`, so it is never attributed to the
  person who made the triggering commit
- **AND** committed state and the strategic index are unchanged

#### Scenario: Auto-commit visibility

- **WHEN** a user lists mutations for an instance
- **THEN** ripple-generated mutations appear with `source='ripple_auto'` and
  are filterable by this source, whether staged in the working copy or
  committed after a person promoted it

#### Scenario: Auto-commit reversibility

- **WHEN** a person has committed a working copy containing ripple fixes and
  later calls `restore_version`
- **THEN** the fixes are reverted along with all other state, like any other
  committed mutation
- **AND** a fix that was discarded or superseded in the working copy needs no
  reversal

### Requirement: Equilibrium-Triggered Versioning

The system SHALL NOT publish a version from the convergence loop. A version
is published only by a person's action: committing the working copy,
`publish_version`, or the AIM cycle's snapshot step. The equilibrium score of
the state at that moment SHALL be recorded in the version's metadata.

#### Scenario: Auto-publish on equilibrium

- **WHEN** the convergence loop reaches equilibrium, with or without staged
  fixes
- **THEN** no version is published

#### Scenario: No auto-publish on damping

- **WHEN** the convergence loop stops due to damping
- **THEN** no version is published

#### Scenario: Equilibrium recorded on a person's version

- **WHEN** a version is published by committing the working copy or by
  `publish_version`
- **THEN** its metadata includes the equilibrium score of the published state

#### Scenario: Version metadata enrichment

- **WHEN** `list_versions` or `get_version` is called
- **THEN** each version includes its `source` (`manual`, `aim_cycle`,
  `working_copy`, or `convergence` for versions published before this change)
  and `equilibrium_score` where recorded
