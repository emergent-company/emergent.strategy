# Design: Persona registry, families and persona merge tooling

## D1. Persona keys

| Source | Key today | Key after |
|---|---|---|
| `target_users[]` with `id` | `persona:<sanitised name>` | `persona:<per-id>` |
| `target_users[]` without `id` | `persona:<sanitised name>` | unchanged |
| feature inline persona | `persona:<feature persona id>` | unchanged |
| feature entry with `persona_ref` | n/a | no object; `serves` edge to `persona:<per-id>` |
| `persona_families[]` | n/a | `persona_family:<fam-id>` |

Keys of existing objects do not move for instances that adopt nothing, so the
Memory projection of a 2.38 instance is unchanged. A merge changes keys; the
projection drops the merged objects on the next sync like any removed object.

The graph types (`PersonaFamily`) and relations (`belongs_to`, `variant_of`,
`performed_by`; `targets` and `serves` exist) are added to
`internal/decompose/schema.go` until canonical ships the ontology registry
(`adopt-canonical-ontology`).

## D2. merge_personas

Input: `instance_id`, `from[]` (registry IDs or inline feature persona IDs),
`into` (a registry ID), optional `dry_run`. One batch, one mutation per
artifact touched:

- insight analyses: `from` registry entries removed; any `variant_of` or
  family membership pointing at them moved to `into`;
- features: each `persona_ref` in `from` becomes `into`; each inline entry
  whose `id` is in `from` becomes `{persona_ref: into}` plus that entry's
  `current_situation`, `transformation_moment`, `emotional_resolution` and
  `usage_context`; if a feature ends up listing `into` twice, the entries are
  combined and the narratives of the first kept, the second reported;
- track definitions: `participants[].persona_ref` and `target_personas`.

The result lists every artifact and field changed, and every narrative that was
dropped by combining. Rejected: merging in Memory only. The graph is a
projection; a merge that does not change the artifacts is undone by the next
sync.

## D3. Suggestions are deterministic first

`suggest_persona_merges` uses rules that can be explained in one line each:
one ID under several names; roles equal after normalising; role word overlap
above a threshold inside one family or among unassigned personas. An
LLM-assisted pass can be added later behind the same output shape; it is not
needed for the pilot, whose duplicates are of the first two kinds.

## D4. Where suggestions live

Kept in the response and the page, not stored, in this change. The general
suggestion service in `adopt-explicit-strategy-references` takes them over with
3.0.0.

## D5. Order of work

Decomposer and `get_personas` first (read-only, shows the problem), then write
tools and merge, then lift and suggestions, then the page. The canonical
release can go out once the first two are merged.
