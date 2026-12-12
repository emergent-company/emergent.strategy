## MODIFIED Requirements

### Requirement: Deterministic Portfolio Alignment

The system SHALL provide a deterministic portfolio alignment operation that
activates value model components across all four tracks based on roadmap KR
`value_model_target` references. The operation MUST NOT use an LLM. The
operation MUST only modify `active` flags and `activation_notes` — all other
fields (structure, IDs, names, descriptions, UVPs, maturity data) MUST be
preserved. The operation MUST stage its mutations into the instance's working
copy and MUST NOT commit them.

#### Scenario: AIM cycle auto-alignment

- **WHEN** the AIM orchestrated cycle runs
- **AND** the `adapt_strategy` step has staged changes to the roadmap_recipe
- **THEN** the `align_portfolio` step runs automatically after `adapt_strategy`
- **AND** reads the roadmap KRs from the projected state
- **AND** for each track with KR targets (including Product), sets `active: true` on L3 sub-components referenced by at least one KR
- **AND** sets `active: false` on L3 sub-components not referenced by any KR
- **AND** propagates activation upward (L2 active if any child L3 active; L1 active if any child L2 active)
- **AND** writes `activation_notes` on each activated L3 citing the KR ID and description
- **AND** preserves all non-activation fields (layers, components, IDs, names, descriptions, UVPs, maturity)
- **AND** stages the value model mutations into the working copy
- **AND** the cycle continues to `snapshot_cycle`

#### Scenario: No-op skipped

- **WHEN** the alignment operation computes activation state for a track
- **AND** the computed activation state is identical to the projected state
- **THEN** no mutation is created for that track

#### Scenario: No KR targets populated

- **WHEN** the alignment operation runs
- **AND** no KRs in the roadmap have `value_model_target` fields
- **THEN** no mutations are created
- **AND** the operation completes without error

#### Scenario: Structural preservation

- **WHEN** the alignment operation processes any value model (including Product)
- **THEN** only the `active` flag on L1, L2, and L3 entries and `activation_notes` on L3 entries are modified
- **AND** all other fields (layer names, component IDs, descriptions, UVPs, maturity data, high_level_model, track_maturity) are preserved unchanged

#### Scenario: Unresolvable component path

- **WHEN** a KR has a `value_model_target.component_path` that does not match any L3 sub-component in the value model
- **THEN** the system logs a warning
- **AND** includes the unresolvable path in the alignment summary
- **AND** continues processing other KR targets

### Requirement: Periodic Instance Consistency Check

The system SHALL run a periodic consistency check for each strategy instance,
triggered by the heartbeat ticker. The check MUST be idempotent — running it
on a healthy instance produces no mutations. Each sub-check MUST be independent
so that a failure in one does not block others. The check MUST NOT commit
strategy content.

#### Scenario: Consistency check runs on heartbeat

- **WHEN** the heartbeat ticker evaluates instances
- **THEN** for each instance, the system runs the consistency check
- **AND** the check includes value model alignment, missing definition backfill, stale run cleanup, and stale working copy detection
- **AND** results are recorded in the activity log

#### Scenario: Value model alignment drift detected

- **WHEN** the consistency check runs
- **AND** the value model `active` flags do not match current KR targets
- **THEN** the system runs `AlignPortfolio` to correct the drift
- **AND** stages the corrective mutations into the working copy
- **AND** does not stage them again while an identical correction is already staged there

#### Scenario: Missing canonical definitions detected

- **WHEN** the consistency check runs
- **AND** one or more non-product tracks have zero canonical definitions installed
- **THEN** the system prepares the missing definitions from embedded templates
- **AND** stages the definition mutations into the working copy

#### Scenario: Stale skill run detected

- **WHEN** the consistency check runs
- **AND** a skill run has been in `running` status for more than 10 minutes
- **THEN** the system marks the run as `failed` with error "stale run: exceeded 10 minute timeout"

#### Scenario: Orphaned staged mutation detected

- **WHEN** the consistency check runs
- **AND** the instance's working copy has had no change for longer than the configured age (default 14 days)
- **THEN** the system logs a warning with the batch ID and age
- **AND** does not auto-discard the batch (human decision required)
