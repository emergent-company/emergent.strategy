## ADDED Requirements

### Requirement: Projection Written As Source Changesets

The system SHALL write an instance's graph projection to emergent.memory as
changesets from one registered Memory source per deployment and Memory
project. Each item SHALL carry its scoped Memory key as `external_id`, and each
object the manifest's `source_revision` and `revision_seq` as
`external_revision` and `external_revision_seq`.

#### Scenario: Ingest writes source-owned objects
- **WHEN** an instance in changeset write mode is ingested
- **THEN** every object in its projection exists in Memory with
  `data_class = source` and `owner_source_id` equal to the deployment's source

#### Scenario: Large instance is split into several changesets
- **WHEN** an instance's projection holds more than 500 objects
- **THEN** ingest sends several changesets that share one generation, with all
  object batches before relationship batches and withdrawals last

#### Scenario: Unchanged content is not rewritten
- **WHEN** an instance is re-ingested without any artifact change
- **THEN** every item is reported as skipped or unchanged and no new object
  version is created

---

### Requirement: Changeset Outcomes Gate The Projection Commit

The system SHALL read the per-item outcome of every changeset it sends. The
projection manifest SHALL be replaced only when every item of every changeset
in the ingest was created, updated or skipped. A refused or failed item SHALL
fail the ingest, leave the previous manifest in force, and keep the instance
marked dirty.

#### Scenario: Another source owns an object
- **WHEN** a changeset item is refused because another source owns the object
- **THEN** the ingest fails, the previous manifest stays in force, and the
  refusal is logged with the owning source id

#### Scenario: Ingest stops between changesets
- **WHEN** an ingest fails after some changesets were applied
- **THEN** the manifest is not replaced and the next successful ingest
  withdraws any object that is not in its projection

---

### Requirement: Removal Through Withdrawals

The system SHALL remove objects and relationships it pushed as a source by
withdrawing them through that source, both when they fall out of an instance's
projection and when an instance is purged. It SHALL use direct deletion only
for objects written before the instance switched to changeset write mode.

#### Scenario: Artifact removed from an instance
- **WHEN** an artifact is removed and the instance is re-ingested
- **THEN** its objects and relationships are withdrawn through the source and
  no longer appear in reads

#### Scenario: Instance purged
- **WHEN** an instance in changeset write mode is deleted
- **THEN** every record it pushed is withdrawn through the source

---

### Requirement: Migration From Upsert Without Duplicates

The system SHALL switch each instance from upsert to changeset writes
separately, and SHALL remove the instance's previously upserted objects before
its first changeset ingest, so that no strategy key exists twice in Memory.

#### Scenario: Instance switches write mode
- **WHEN** an instance switches to changeset write mode
- **THEN** its legacy objects are purged, a full changeset ingest runs, and the
  projection self-check finds every manifest key as exactly one source-owned
  object

#### Scenario: Reads during the switch
- **WHEN** a semantic read arrives for an instance between the purge and the
  first completed changeset ingest
- **THEN** the read fails closed with the graph-not-ready error and returns no
  data from any other instance
