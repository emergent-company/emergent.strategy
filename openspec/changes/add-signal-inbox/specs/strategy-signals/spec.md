## ADDED Requirements

### Requirement: Signal Inbox

The system SHALL keep one inbox of signals per strategy instance. Every reason
to reconsider the strategy SHALL be a signal in it with an origin: `ripple`, `council`,
`watchdog`, `evidence`, `time`, `edit`, or the name of a configured source.

#### Scenario: One list for every origin

- **WHEN** `list_signals` is called for an instance
- **THEN** signals of every origin are returned in one list, sorted by
  severity, filterable by origin, type, status and target artifact
- **AND** the default status filter is `active`

#### Scenario: Evidence raises a signal

- **WHEN** an evidence item is ingested
- **THEN** one signal of type `evidence` is raised that points to the item
- **AND** it is resolved when the item is marked processed

#### Scenario: Watchdog finding is recorded once

- **WHEN** two consecutive heartbeat passes report the same watchdog finding
  for the same artifact
- **THEN** the inbox holds one signal for it
- **AND** the signal is resolved on the first pass where the finding is gone

### Requirement: Edit Signals

The system SHALL treat a proposed change to the strategy as a signal. Raising
one SHALL NOT change the implemented strategy.

#### Scenario: Edit with content

- **WHEN** `raise_signal` is called with content for an artifact
- **THEN** the content is staged into the instance's working copy
- **AND** the signal has status `planned` and names the pending change

#### Scenario: Edit without content

- **WHEN** `raise_signal` is called with a description and no content
- **THEN** an `active` signal of type `edit` is recorded for AIM to handle

#### Scenario: Write tools record why

- **WHEN** a write tool stages a change into the working copy
- **THEN** an `edit` signal with status `planned` is recorded for that change,
  with the batch description when one was given

### Requirement: Signal Sources

Each instance SHALL be able to configure the signal sources it accepts: a
name, a kind, the artifacts a reading concerns, and optional rules that set a
reading's severity. The system SHALL NOT store definitions, targets or history
of a source's figures beyond the signals themselves.

#### Scenario: Reading from a configured source

- **WHEN** `ingest_signal` is called with a configured source and a payload
- **THEN** a signal with that source as origin is recorded, concerning the
  artifacts the source is configured for
- **AND** its severity is set by the first matching rule, or `info` when no
  rule matches

#### Scenario: Unconfigured source is refused

- **WHEN** `ingest_signal` names a source the instance has not configured
- **THEN** the call is refused and no signal is recorded

#### Scenario: Repeated reading

- **WHEN** a reading arrives with the same `external_ref` from the same source
  as an existing signal
- **THEN** that signal is updated and no second signal is recorded

### Requirement: Inbox Triage

The heartbeat SHALL evaluate each instance's open signals in one place and
choose between proposing a full AIM cycle and drafting a small change. Neither
outcome SHALL change the implemented strategy without the approver's
promotion.

#### Scenario: Full cycle

- **WHEN** the instance's cycle thresholds are crossed
- **THEN** one cycle proposal is created that states which signals caused it

#### Scenario: Small change

- **WHEN** an `active` signal of severity `warning` or higher concerns a
  specific artifact
- **AND** no cycle is proposed or running and small changes are enabled
- **THEN** AIM drafts a change to that artifact into the working copy
- **AND** the signal becomes `planned`

#### Scenario: One small change per artifact

- **WHEN** a second signal concerns an artifact that already has a pending
  small change
- **THEN** no second draft is started; the signal stays `active`
