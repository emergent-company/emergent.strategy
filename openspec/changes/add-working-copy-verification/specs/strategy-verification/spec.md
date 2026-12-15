## ADDED Requirements

### Requirement: Working Copy Verification

The system SHALL verify an instance's working copy in a fixed order:
deterministic gates first, then a council of experts. Verification SHALL read
the projected state and SHALL NOT change the working copy or the implemented
strategy.

#### Scenario: Gates run before the council

- **WHEN** a pending artifact fails schema validation
- **THEN** the verification fails at the gate
- **AND** no expert is run

#### Scenario: Verification follows a change

- **WHEN** the working copy changes and its convergence run has ended
- **THEN** a verification of the new state starts
- **AND** an unfinished verification of an older state is cancelled

#### Scenario: Promotion needs a verification of the current state

- **WHEN** the approver promotes a working copy whose current state has no
  finished verification, or whose verification failed a gate
- **THEN** the promotion is refused with the reason

### Requirement: Council Verdicts

Each expert SHALL return a verdict of approve or request changes with
findings. A finding of severity `warning` or higher SHALL name an artifact and
quote it, and the system SHALL check the quote against that artifact.

#### Scenario: Founded finding becomes a signal

- **WHEN** a blocking expert returns a finding whose quote occurs in the cited
  artifact
- **THEN** an `active` signal with origin `council` is recorded for the
  pending change it concerns, with the expert, the quote and the change's
  mutation id

#### Scenario: Unfounded finding does not count

- **WHEN** a finding's quote does not occur in the cited artifact
- **THEN** the finding is recorded as unfounded with severity `info`
- **AND** it does not count against consensus

#### Scenario: Verdict applies to one state

- **WHEN** a pending change is replaced
- **THEN** the `council` signals tied to the replaced change are resolved as
  stale

#### Scenario: Approver overrides

- **WHEN** the approver promotes a working copy that has open blocking
  findings and gives a reason
- **THEN** the promotion proceeds and the reason is recorded on the version

### Requirement: Experts

An expert SHALL be configured per instance as a model class, a mode, a status
and one or more skills, each skill asking one question. An expert with status
`advisory` SHALL NOT block.

#### Scenario: Default council

- **WHEN** an instance has no verification configuration
- **THEN** the default profile from the instance's installed pack is used

#### Scenario: Advisory expert

- **WHEN** an `advisory` expert requests changes
- **THEN** its findings are recorded as `info` signals
- **AND** promotion does not require an override reason for them

#### Scenario: Expert has no write access

- **WHEN** an expert runs in `agent` mode
- **THEN** only read tools on an allowlist are available to it
- **AND** it makes at most the configured number of tool calls

### Requirement: Verification Bounds

Automatic revision in response to the council SHALL be bounded and SHALL
never touch a person's change.

#### Scenario: Rounds are capped

- **WHEN** the council has requested changes in the configured maximum number
  of rounds for one working copy
- **THEN** no further automatic revision is made
- **AND** the working copy waits for a person

#### Scenario: A person's change is not revised

- **WHEN** a finding concerns a pending change whose origin is `author`
- **THEN** the change is left as it is and the finding waits for a person
