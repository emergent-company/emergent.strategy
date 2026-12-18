# Design: Format-preserving sync

## Base

The base is the file as it is on the branch the sync pull request starts
from, read with `GetTree` and `GetBlob` (both exist in `internal/github`).
Diffing against the repository file, not against the last synced payload,
means a hand edit in the repository is treated like any other difference: the
payload wins, and only the fields that differ are touched.

## Patch rules (`internal/yamlpatch`)

`Patch(base []byte, payload any, order KeyOrder) ([]byte, Report, error)`

| Node | Rule |
|---|---|
| Mapping | Keys in both: recurse. Key only in base: remove it with its comments. Key only in payload: insert it after its nearest preceding sibling in schema order, else at the end. |
| Sequence | If every item in base and payload is a mapping with the same identity key (`id`, else `capability_id`, `feature_id`, `key`), match items by it; keep base order, append new items. Otherwise match by index when lengths are equal. Otherwise replace the sequence node; its inner comments are reported as lost. |
| Scalar | Equal value: untouched. Different: replace the value, keep the node's head, line and foot comments, and keep its style (quoted, literal, folded) when that style can hold the new value. |
| Kind change | Replace the node; comments on the key are kept. |

The `Report` lists replaced sequences and dropped comments per file.

## Check and fallback

After patching, the text is parsed and compared with the payload (deep
equality on the normalised form the importer uses). On a mismatch, a missing
or unparseable base, or a patch error, the file is written in full and the
pull request body lists it under "Rewritten in full" with the reason. A sync
never fails because a patch failed.

## Key order for full writes

Full writes order mapping keys by the property order of the artifact type's
canonical JSON schema (pinned version), recursively, and alphabetically for
keys the schema does not name. `_epf.yaml` uses `_epf_anchor_schema.json`.

## Cost

One `GetTree` per sync and one `GetBlob` per written file. Sync already reads
the tree for PR merge detection in some paths; the tree is fetched once and
shared.
