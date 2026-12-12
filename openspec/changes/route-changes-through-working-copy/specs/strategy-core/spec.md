## ADDED Requirements

### Requirement: Working Copy

The system SHALL keep at most one open working copy per strategy instance: a
staged batch, marked `kind: working_copy` in `batch_metadata`, that holds the
next version in progress. The working copy SHALL NOT affect current-state
reads. It becomes part of the implemented strategy only when the instance's
approver commits it.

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

- **WHEN** the instance's approver commits the working copy
- **THEN** its mutations become committed state
- **AND** a version is published with `source='working_copy'`, the
  equilibrium score of the committed state, and a summary of the ripple fixes
  it contained

#### Scenario: Stale working copy is refused

- **WHEN** the approver commits a working copy in which an artifact's mutation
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

### Requirement: Single Change Path

Every change to an instance's strategy SHALL reach committed state the same
way: staged into the instance's working copy, checked there, and promoted by
the instance's approver. No write path SHALL commit to an instance outside a
promotion of its working copy.

#### Scenario: Write tools stage into the working copy

- **WHEN** a person or an agent calls any write tool or web edit action for an
  instance
- **THEN** the mutation is staged into that instance's working copy with its
  origin (the actor and source)
- **AND** committed state is unchanged

#### Scenario: AIM steps stage into the working copy

- **WHEN** an AIM cycle step produces a draft (assessment report, calibration
  memo, strategy or foundation rewrites, portfolio alignment)
- **THEN** the draft is staged into the working copy with origin kind `aim`,
  the run id and the step name
- **AND** a later step in the same cycle reads the projected state, so it
  sees the drafts of the steps before it
- **AND** the step's human gate decides whether the cycle continues, not
  whether anything is committed

#### Scenario: Server maintenance stages into the working copy

- **WHEN** the periodic consistency check finds value model alignment drift
  or missing canonical definitions
- **THEN** its corrective mutations are staged into the working copy with
  origin kind `maintenance`
- **AND** committed state is unchanged

#### Scenario: Only promotion commits

- **WHEN** `commit_batch` is called with a batch that is not the instance's
  working copy
- **THEN** the call is refused and names the working copy to review instead

#### Scenario: Import into an existing instance

- **WHEN** a GitHub import or a `restore_version` targets an instance that
  already has committed state
- **THEN** the resulting artifact changes are staged into the working copy
- **AND** the first import into an empty instance is staged the same way and
  becomes the first promotion

### Requirement: Approver

Each instance SHALL have one approver role. Only an actor holding it SHALL
promote or discard the working copy. Staging SHALL NOT require it.

#### Scenario: Approver promotes

- **WHEN** an actor holding the instance's approver role commits the working
  copy
- **THEN** the promotion proceeds and the version records that actor as
  approver

#### Scenario: Others cannot promote

- **WHEN** any other actor, including an agent token without the role, tries
  to commit or discard the working copy
- **THEN** the call is refused and committed state is unchanged

#### Scenario: Default approver

- **WHEN** an instance has no approver assigned
- **THEN** the owners of its workspace hold the role
