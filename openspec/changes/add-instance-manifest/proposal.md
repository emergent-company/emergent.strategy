# Change: Strategy-server owns the instance manifest (`_epf.yaml`, `_meta.yaml`)

## Why

Issue #255, raised from review of a customer instance repository: the
instance's schema version pin lives only in the server's instance record and
never reaches the repository.

What the server does today (`apps/strategy-server`, main `b34d278`):

- `ExportInstance` (`domain/strategy/export.go:178`) exports artifacts only.
  `export_instance_yaml` and `sync_to_github` both build on it, so neither
  writes `_epf.yaml` or `_meta.yaml`.
- Import (`internal/epfimport/parse.go:195`) takes the product name from the
  two files and drops the rest. `internal/decompose/decompose.go:476-487` does
  the same.
- `upgrade_instance_schema apply=true` calls `SetSchemaVersion`
  (`domain/instance/service.go:479`), which updates one database column.

So a repository's anchor file keeps whatever version it had when it was
imported, while the server validates against another. The gap is wider than
the version:

- `_epf.yaml` carries `adopted_canonical` and `canonical_definitions`
  (`epf-canonical/schemas/_epf_anchor_schema.json`). Both change how an
  instance is validated. The server never reads them, so it can judge an
  instance differently from what the instance declares.
- `instance_id` is ignored on import, so every import mints a new id. The
  Emergent instance's own `_epf.yaml` records that this has already caused a
  silent identity split once and will again on the next fresh import.
- Repositories whose EPF content may only be changed through the server have
  no way at all to bring these two files into line.

Decision (Nikolai, 2026-12-18): the server owns both files as the instance
manifest. It is in scope for the product, not left to the repository.

## What Changes

1. **The manifest is instance content.** Import keeps the full content of
   `_epf.yaml` and `_meta.yaml` on the instance, as two reserved artifacts,
   instead of reading one field and dropping the rest.
2. **Export writes it.** `export_instance_yaml` and `sync_to_github` write both
   files, with the fields the server owns (`instance_id`, `epf_version`) set
   from the instance record and everything else as stored.
3. **The manifest governs validation.** `adopted_canonical` and
   `canonical_definitions` are read from the stored anchor.
4. **The pin is a manifest change.** Moving the schema version changes the
   anchor's `epf_version` and goes through the same path as every other
   change: the working copy and the approver
   (`route-changes-through-working-copy`). The pin and the file cannot drift
   apart again.
5. **Identity is the server's.** On import a differing `instance_id` is
   reported and replaced by the server's id, which export then writes back.

## Out of scope

- Other non-EPF files under the instance root (`README.md`, reports,
  `openspec/`): see issue #235.
- A canonical schema for `_meta.yaml`. It has none today; the server stores
  and returns it as is, and only sets its version field.

## Impact

- Specs: `epf-strategy-server` (ADDED: Instance Manifest).
- Code: `internal/epfimport`, `internal/decompose`, `domain/strategy/export.go`,
  `domain/sync`, `domain/instance` (`SetSchemaVersion`),
  `internal/mcpserver/schema_pin.go`, validation of adopted canonical
  definitions.
- Relies on `preserve-yaml-format-on-sync` so the files keep their comments.
- Depends on `route-changes-through-working-copy` for how a pin change is
  staged and promoted. Until that lands, a pin change updates the column and
  the anchor in one commit.
- Existing instances: no stored manifest. Export generates a minimal valid
  anchor and writes no `_meta.yaml` until one is imported or authored.
