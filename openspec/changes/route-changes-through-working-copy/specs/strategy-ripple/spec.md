## MODIFIED Requirements

### Requirement: Convergence Loop

The system SHALL run a convergence loop after every promotion and after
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

#### Scenario: Sensing after a promotion

- **WHEN** the loop runs after the working copy was promoted
- **THEN** it senses on committed state
- **AND** any fixes it produces are staged into a new working copy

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
- **AND** it is resolved only when the approver commits the working copy, by the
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
is published only by a person's action: promoting the working copy or
`publish_version`. The AIM cycle's `snapshot_cycle` step asks the approver to
promote the working copy; it does not publish by itself. The equilibrium score of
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
- **THEN** each version includes its `source` (`manual`, `working_copy`, or
  `aim_cycle` and `convergence` for versions published before this change)
  and `equilibrium_score` where recorded
