## ADDED Requirements

### Requirement: Instance Manifest

The system SHALL keep an instance's `_epf.yaml` and `_meta.yaml` as instance
content (the instance manifest), stored as the reserved artifacts `_epf` and
`_meta`, and SHALL write them on every export and GitHub sync. The anchor's
`instance_id` and `epf_version`, and the version field of `_meta.yaml`, SHALL
follow the instance record. Every other field SHALL be kept as stored.

#### Scenario: Import keeps the whole manifest

- **WHEN** an instance is imported from a directory that has `_epf.yaml` and
  `_meta.yaml`
- **THEN** both are stored in full as the reserved artifacts `_epf` and `_meta`
- **AND** they are left out of Memory decomposition, quality checks and
  default artifact listings

#### Scenario: Export and sync write the manifest

- **WHEN** `export_instance_yaml` or `sync_to_github` runs for an instance with
  a stored manifest
- **THEN** the output contains `_epf.yaml` and `_meta.yaml` at the instance root
- **AND** `instance_id` is the instance's id and `epf_version` is its schema pin
- **AND** every other field matches the stored content

#### Scenario: Round trip loses nothing

- **WHEN** an instance is imported and then exported without changes
- **THEN** the exported manifest files parse to the same content as the
  imported ones, except for the fields the server owns

#### Scenario: Pin change reaches the repository

- **WHEN** `upgrade_instance_schema apply=true` moves an instance to another
  version and the change is promoted
- **THEN** the instance's `schema_version` and the anchor's `epf_version` hold
  the new version
- **AND** the next export or sync writes it into both files

#### Scenario: Pin change goes through the single change path

- **WHEN** an instance's schema version is changed
- **THEN** the change is staged into the instance's working copy as a change to
  `_epf` and becomes effective only when the approver promotes it

#### Scenario: Manifest governs validation

- **WHEN** the stored anchor lists ids in `adopted_canonical` or sets
  `canonical_definitions`
- **THEN** validation of the instance treats those definitions as the anchor
  declares

#### Scenario: Differing instance id on import

- **WHEN** the imported `_epf.yaml` has an `instance_id` other than the
  instance's id
- **THEN** the stored anchor holds the instance's id
- **AND** the import result reports the replaced id

#### Scenario: Instance with no stored manifest

- **WHEN** an instance with no stored `_epf` is exported
- **THEN** a minimal anchor valid against `_epf_anchor_schema.json` is
  generated from the instance record and written
- **AND** no `_meta.yaml` is written
