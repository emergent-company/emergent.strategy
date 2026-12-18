# Design: Instance manifest

## Where the manifest is stored

Two reserved artifacts per instance, keys `_epf` and `_meta`, types
`instance_anchor` and `instance_meta`.

Considered: two jsonb columns on `strategy_instances`. Rejected, because the
manifest then has no revisions, cannot be staged in the working copy, and a
pin change would bypass the single change path. As artifacts the manifest gets
history, versions, staging and review for free.

Reserved artifacts are:

- validated against `_epf_anchor_schema.json` (`_epf`) or not at all (`_meta`,
  which has no canonical schema);
- left out of Memory decomposition, quality checks, coverage, and default
  artifact listings and search;
- exported to `<base>/_epf.yaml` and `<base>/_meta.yaml`, at the instance root
  and not under a phase folder.

## Fields the server owns

| File | Field | Source |
|---|---|---|
| `_epf.yaml` | `instance_id` | instance id |
| `_epf.yaml` | `epf_version` | instance schema pin |
| `_meta.yaml` | `instance.epf_version` (or top-level `epf_version`, whichever the stored file uses) | instance schema pin |

Every other field is kept as stored, comments excepted: the server stores
parsed YAML, so comments in the files do not survive a round trip. That is
stated in the export's response the first time it overwrites a file with
comments.

`product_name` is not forced from the instance name. Renaming an instance and
renaming the product are different acts.

## The pin

`epf_version` in the anchor and `schema_version` on the instance are one value.
`upgrade_instance_schema apply=true` stages a change to `_epf` (and `_meta`)
in the working copy; promoting the working copy sets `schema_version` in the
same transaction. Before the working copy exists, `SetSchemaVersion` writes
both in one commit.

## Import

- `_epf.yaml` and `_meta.yaml` are stored as the reserved artifacts.
- `schema_version` is taken from the anchor's `epf_version` when the import
  creates the instance and no pin is given. Into an existing instance the
  anchor's version is staged like any other change.
- A differing `instance_id` is replaced by the server's id and reported in the
  import result (`instance_id_replaced: {from, to}`).
- An anchor that fails its schema is stored, reported as a validation finding,
  and still exported, so a repository is never left without its anchor.

## Instances with no stored manifest

Export generates an anchor from the record: `epf_anchor: true`,
`version: 1.0.0`, `instance_id`, `created_at` (instance creation time),
`epf_version`, `product_name` (instance name), and stores it as `_epf` on the
next commit so it is generated once. No `_meta.yaml` is written.
