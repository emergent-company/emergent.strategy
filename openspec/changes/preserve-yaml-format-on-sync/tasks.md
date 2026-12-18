# Tasks

## 1. `internal/yamlpatch`

- [ ] 1.1 Test first, from Emergent instance files: changing one scalar changes
      one line; comments and order elsewhere are byte-identical.
- [ ] 1.2 Mapping rules: keep, remove with comments, insert in schema order.
- [ ] 1.3 Sequence rules: match by identity key, by index, else replace and
      report.
- [ ] 1.4 Scalar rules: keep comments and style.
- [ ] 1.5 Check: output parses to the payload; mutation-check that a broken
      patch is caught and falls back.

## 2. Schema key order

- [ ] 2.1 Test first: a full write of a feature definition starts with `id`,
      `name`, in schema order.
- [ ] 2.2 Use it in `jsonToYAML` for `export_instance_yaml` and for sync
      fallbacks.

## 3. Sync

- [ ] 3.1 Read the base tree once per sync; read the blob of each written file.
- [ ] 3.2 Patch each file; fall back and record the reason.
- [ ] 3.3 "Rewritten in full" section in the pull request body.
- [ ] 3.4 `full=true` leaves files whose patch changes nothing out of the
      commit.
