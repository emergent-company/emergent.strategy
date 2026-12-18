## ADDED Requirements

### Requirement: REST API Availability

The system SHALL serve a REST API under `/api/v1` on the same server as MCP
and the web UI, and SHALL publish its OpenAPI 3.1 document at
`/api/v1/openapi.json`.

#### Scenario: OpenAPI document describes every operation

- **WHEN** a client requests `/api/v1/openapi.json`
- **THEN** the response is an OpenAPI 3.1 document listing every registered
  operation with its input and output schemas

### Requirement: REST Authentication and Authorisation

The system SHALL authenticate REST requests with the same credentials as MCP
(Zitadel session or access token) and SHALL apply the same instance access
rules. Every operation SHALL be classified as read or write; an unclassified
operation SHALL be treated as write.

#### Scenario: Unauthenticated request rejected

- **WHEN** `AUTH_ENABLED=true` and a request arrives without valid credentials
- **THEN** the server returns 401 with a problem-details body

#### Scenario: Read-only token cannot write

- **WHEN** a read-only access token calls a write operation
- **THEN** the server returns 403 and nothing is staged

#### Scenario: Scoped token sees one instance

- **WHEN** a token scoped to one instance lists instances
- **THEN** only that instance is returned

### Requirement: REST Read Operations

The system SHALL expose read operations for instances, artifacts and their
sections, features, value model, roadmap, Key Results with the repositories
that deliver them, versions and diffs, evidence, signals, AIM cycles and YAML
export, each returning the same data as the matching MCP tool.

#### Scenario: Parity with MCP

- **WHEN** a REST read operation and its matching MCP tool are called for the
  same instance and arguments
- **THEN** both return the same data

#### Scenario: Paginated list

- **WHEN** a list has more items than `limit`
- **THEN** the response carries `next_cursor`, and a request with that cursor
  returns the next page

### Requirement: REST Writes Go Through the Working Copy

The system SHALL NOT change an instance's live strategy from any REST
operation. Write operations SHALL stage into the instance's working copy, and
only the instance approver SHALL promote it.

#### Scenario: PUT stages, does not commit

- **WHEN** a client with write access PUTs an artifact
- **THEN** the change is in the working copy and the live artifact is
  unchanged

#### Scenario: Promotion is the approver's

- **WHEN** a caller who is not the instance approver calls promote
- **THEN** the server returns 403 and the working copy is unchanged

### Requirement: REST Signal Intake

The system SHALL accept signals and readings from configured sources over
REST, with the same rules as `raise_signal` and `ingest_signal`.

#### Scenario: Unconfigured source refused

- **WHEN** a reading arrives for a source not in the instance's signal
  source config
- **THEN** the server returns 422 and no signal is recorded
