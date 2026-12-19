# Change: Persona registry, families and persona merge tooling

## Why

Issue #257, from a pilot instance: personas are fragmented, and the lists built
on them are unusable. The pilot instance has 102 persona IDs across 44 feature
definitions (176 entries); 87 IDs are used by one feature only, one board role
exists under 9 IDs, and 9 IDs carry different names in different features.
The pilot asked the strategy-server team to own the fix in canonical and in the
server. Decision (Nikolai, 2026-12-19): ship it in two steps, an additive
canonical 2.39.0 first (epf-canonical `add-persona-registry`) and required
references in 3.0.0 (`unify-reference-identity`). This change is the server's
part of the first step.

What the server does today (`apps/strategy-server`, main):

- Feature personas become `Persona` objects keyed by the feature persona `id`;
  the first description seen wins and later names for the same ID are dropped
  (`internal/decompose/decompose.go:1224`, `seenPersonas`). Different IDs for
  one role are never related.
- Insight personas (`target_users`) become `Persona` objects keyed by their
  sanitised name (`decompose.go:735`). They never share a key with a feature
  persona, so the instance-level personas and the feature personas are two
  unconnected sets.
- `get_personas` reads only `target_users` (view `personas`), so it shows two
  personas for the pilot instance while its features use 102.
- There is no persona write tool. Consolidating means rewriting every affected
  feature by hand with `update_feature`, and an instance that may only be
  edited through the server, as the pilot's is, cannot do that at any scale.
- Only the product track has persona objects; `participants[].role` in the
  other tracks is free text.

## What Changes

1. **Adopt EPF 2.39.0.** Embedded schemas, templates and the UI coverage gate,
   following "Bumping the canonical version" in `apps/strategy-server/AGENTS.md`.
2. **Decomposer reads the registry.** A registry persona with an `id` is keyed
   by that `id`; `PersonaFamily` objects come from `persona_families`;
   `belongs_to` and `variant_of` edges come from `family` and `variant_of`; a
   feature's `serves` edge comes from `persona_ref`, and a referencing entry
   creates no persona object. `performed_by` and `targets` edges come from
   `participants[].persona_ref` and `target_personas`. Inline personas keep
   today's behaviour, so 2.38 instances decompose as before.
3. **`get_personas` returns the hierarchy.** Family → persona → the
   definitions that use it, with filters by family and kind, within the usual
   size budget. Inline feature personas that are not in the registry are
   listed in their own section, grouped by ID with every name seen and a
   feature count, so the fragmentation is visible.
4. **Write tools.** `upsert_persona_family`, `upsert_persona`, and
   `merge_personas(from[], into)`, which rewrites every reference in one batch:
   registry entries, `persona_ref` in features, `participants[].persona_ref`,
   `target_personas` and `variant_of`. Inline personas named in `from` become
   reference entries that keep their feature-specific narratives. A
   `dry_run` returns the list of artifacts and fields it would change.
5. **Lift and suggest.** `lift_personas` stages one registry persona per
   distinct inline persona ID (all names kept for review) and rewrites the
   features to reference it. `suggest_persona_merges` returns merge and family
   suggestions (same ID under several names, near-identical roles, same role
   words); accepting one stages a `merge_personas`. Suggestions are never
   written into artifacts on their own. The web UI shows them on a personas
   page with accept and reject.
6. **All of it stages.** Every write above stages a batch through the same path
   as other write tools, and so into the working copy once
   `route-changes-through-working-copy` is implemented. Nothing commits on its
   own; a person promotes the change.
7. **Validation.** Unresolved persona and family references are errors;
   kind mismatches, near-duplicate roles in a family, oversized families and
   leftover inline personas are warnings, the same rules as canonical.

## Impact

- Affected specs: new capability `strategy-personas`.
- Affected code: `internal/embedded`, `internal/decompose` (schema and
  persona extraction), `internal/mcpserver` (persona view and tools),
  `internal/domain/strategy` (batch rewrite for merge), `internal/handler` and
  `internal/ui` (personas page), `self-model.json`.
- Depends on epf-canonical `add-persona-registry` (EPF 2.39.0); the canonical
  release waits for this change so the pilot can use it through the server.
- Related: `route-changes-through-working-copy` (write path),
  `adopt-explicit-strategy-references` (3.0.0; makes `persona_ref` required
  and moves persona suggestions into its general suggestion service),
  `fence-memory-graph-per-instance` (re-projection after a merge).
- epf-cli is in maintenance mode: it gets the 2.39.0 schemas through its sync,
  must still pass its tests, and gains no persona tools.
- Test data: a synthetic fixture with the pilot's shape (many IDs per role,
  one ID under several names), no customer text. The pilot's worked
  consolidation (102 IDs to 10 families and 20 personas) is used only outside
  the repository, reported as counts.
