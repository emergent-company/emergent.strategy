## ADDED Requirements

### Requirement: Format-Preserving Sync

When `sync_to_github` writes an artifact file that already exists on the
target branch, the system SHALL change only the parts of the file whose
content differs from the artifact's payload, keeping comments, key order and
scalar style elsewhere. The written file SHALL parse to exactly the payload.
When a file cannot be patched, the system SHALL write it in full and name it
in the pull request.

#### Scenario: Changing one field keeps the rest of the file

- **WHEN** one field of an artifact changes and the instance is synced
- **THEN** the file in the sync pull request differs from the repository file
  only in that field's lines
- **AND** comments and key order elsewhere in the file are unchanged

#### Scenario: Comment on a changed scalar is kept

- **WHEN** a scalar that has a line comment or a head comment changes
- **THEN** the new value is written and the comment stays attached to it

#### Scenario: List items are matched by id

- **WHEN** an item is added to or removed from a list whose items have `id`
- **THEN** only that item's lines are added or removed
- **AND** comments on the other items are unchanged

#### Scenario: Patched text is checked

- **WHEN** the patched text does not parse to exactly the payload
- **THEN** the file is written in full instead
- **AND** the pull request body lists it under "Rewritten in full" with the
  reason

#### Scenario: Missing or unparseable base

- **WHEN** the file does not exist on the target branch, or does not parse
- **THEN** it is written in full with keys in canonical schema order

#### Scenario: Full writes follow schema order

- **WHEN** a file is written in full, by sync or by `export_instance_yaml`
- **THEN** mapping keys follow the property order of the artifact's canonical
  schema, and keys the schema does not name follow in alphabetical order

#### Scenario: Full sync leaves unchanged files out

- **WHEN** `sync_to_github` runs with `full=true` and an artifact's patch
  changes nothing in its file
- **THEN** that file is not part of the commit
