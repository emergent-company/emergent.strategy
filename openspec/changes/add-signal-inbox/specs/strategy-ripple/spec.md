## MODIFIED Requirements

### Requirement: Signal Lifecycle

The system SHALL manage signal lifecycle through five states (`active`,
`acknowledged`, `planned`, `resolved`, `dismissed`) with corresponding MCP
tools, for signals of every origin.

#### Scenario: List active signals

- **WHEN** `list_signals` is called
- **THEN** active signals are returned sorted by severity (critical first),
  filterable by origin, type, severity, status, and target artifact

#### Scenario: Acknowledge signal

- **WHEN** `acknowledge_signal` is called
- **THEN** the signal status changes to `acknowledged` (seen but not fixing now)

#### Scenario: Resolve signal

- **WHEN** `resolve_signal` is called with an optional batch ID
- **THEN** the signal status changes to `resolved` and is linked to the
  resolving batch

#### Scenario: Dismiss signal

- **WHEN** `dismiss_signal` is called with a reason
- **THEN** the signal status changes to `dismissed` with the reason in metadata
- **AND** dismissed signals are excluded from equilibrium scoring

#### Scenario: Auto-resolve on update

- **WHEN** a working copy is promoted
- **THEN** every signal tied to one of its changes is resolved
- **AND** active ripple signals targeting a promoted artifact are resolved

#### Scenario: Planned while a change is pending

- **WHEN** a pending change in the working copy, or a running cycle, carries a
  signal's id
- **THEN** the signal status is `planned`
- **AND** it returns to `active` if that change or cycle is discarded
