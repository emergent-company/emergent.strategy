# Tasks

## 1. Store the manifest

- [ ] 1.1 Test first: importing a fixture with `_epf.yaml` and `_meta.yaml`
      stores both in full as `_epf` and `_meta`.
- [ ] 1.2 Reserved artifact types `instance_anchor` and `instance_meta`;
      `_epf` validated against `_epf_anchor_schema.json`.
- [ ] 1.3 Leave them out of decomposition, quality checks, coverage and default
      listings and search (`internal/decompose` reads `_epf` for the product
      name instead of the file).
- [ ] 1.4 Import replaces a differing `instance_id` and reports it.

## 2. Write the manifest

- [ ] 2.1 Test first: export and sync output contain both files at the
      instance root with `instance_id` and `epf_version` from the record.
- [ ] 2.2 Round-trip test: import, export, compare.
- [ ] 2.3 Minimal anchor for instances with no stored `_epf`.

## 3. Pin and validation

- [ ] 3.1 Test first: `upgrade_instance_schema apply=true`, then export,
      writes the new version into both files.
- [ ] 3.2 `SetSchemaVersion` updates the column and `_epf` (and `_meta`) in one
      commit; moves to the working copy with
      `route-changes-through-working-copy`.
- [ ] 3.3 Test first: an id in `adopted_canonical` is treated as authored by
      validation.

## 4. Close out

- [ ] 4.1 `task selfmodel:generate` if a tool's description changes.
- [ ] 4.2 Reply on issue #255 with the merged PR.
