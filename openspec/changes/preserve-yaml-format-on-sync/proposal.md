# Change: Sync patches repository files instead of rewriting them

## Why

Found while designing `add-instance-manifest` (issue #255).

The server stores artifacts as parsed JSON. Export (`jsonToYAML`,
`domain/strategy/export.go:146`) writes them back with `yaml.Marshal`, which
drops every comment and sorts keys alphabetically. `sync_to_github` writes only
changed artifacts (`domain/sync/changed.go:131`), so untouched files keep
their text, but the first change to an artifact rewrites its whole file:

- all comments in it are lost. The Emergent instance has 1,288 comment lines
  in 171 of its 195 YAML files, and many carry reasons, not decoration
  (`FIRE/mappings.yaml` has 83; `_epf.yaml` records why `instance_id` changed);
- keys come out in alphabetical order, so `id` lands mid-file;
- the sync pull request shows the whole file as changed, so a reviewer cannot
  see the one field that did change.

With `add-instance-manifest` this would also reach `_epf.yaml` on every pin
change.

Decision (Nikolai, 2026-12-18): sync reads the file from the repository and
changes only the fields that changed, keeping comments and key order.

## What Changes

1. **Patch, don't rewrite.** For each file it writes, sync reads the current
   file from the target branch, parses it as a `yaml.v3` node tree, and applies
   the difference between that file's content and the artifact's payload to
   the tree. Unchanged nodes keep their comments, order and scalar style.
2. **Checked result.** The patched text must parse to exactly the payload. If
   it does not, or the file is missing or unparseable, sync writes the file in
   full and says so in the pull request.
3. **Readable full writes.** A full write orders keys as the canonical schema
   declares them, not alphabetically. `export_instance_yaml`, which has no
   repository file to patch, writes this way too.
4. **Full sync becomes cheap.** With `full=true`, a file whose patch changes
   nothing is left out of the commit.

## Out of scope

- Keeping comments inside the server. Comments live in the repository; the
  server does not store or edit them.
- Comments attached to a node that is removed or replaced go with it.

## Impact

- Specs: `epf-strategy-server` (ADDED: Format-Preserving Sync).
- Code: `domain/sync` (read base files with `GetTree`/`GetBlob`, patch),
  new package `internal/yamlpatch`, `domain/strategy/export.go` (schema key
  order).
- `add-instance-manifest` relies on this so that `_epf.yaml` keeps its
  comments when the pin moves.
