# Tasks

Baseline: `go test ./...` and `task lint` in `apps/strategy-server` and
`apps/epf-cli`.

## 1. Canonical 2.39.0

- [ ] 1.1 Bump to the epf-canonical release with `add-persona-registry`
      ("Bumping the canonical version" in `apps/strategy-server/AGENTS.md`),
      including the UI coverage gate for the new fields.
- [ ] 1.2 Run `apps/epf-cli/scripts/sync-embedded.sh` and the epf-cli tests;
      fix only what breaks (maintenance mode).

## 2. Graph

- [ ] 2.1 Test first: synthetic fixture with registry, families, referencing
      and inline features, and track definitions with `persona_ref`.
- [ ] 2.2 `PersonaFamily`, `belongs_to`, `variant_of`, `performed_by` in
      `internal/decompose/schema.go`.
- [ ] 2.3 Persona keys and edges per design D1; golden test that a 2.38
      fixture decomposes unchanged.

## 3. Read

- [ ] 3.1 Test first, then `get_personas` hierarchy, filters and the
      unregistered section, within the size budget.
- [ ] 3.2 `task selfmodel:generate`.

## 4. Write

- [ ] 4.1 Test first, then `upsert_persona_family` and `upsert_persona`
      (stage a patch of the insight analyses).
- [ ] 4.2 Test first, then `merge_personas` per design D2, including
      `dry_run` and the combine-and-report case.
- [ ] 4.3 Validation rules from "Persona Validation", on stage.
- [ ] 4.4 Mutation-check the merge test: drop the track-definition rewrite and
      confirm the test fails.

## 5. Lift and suggestions

- [ ] 5.1 Test first, then `lift_personas`.
- [ ] 5.2 Test first, then `suggest_persona_merges` (design D3).
- [ ] 5.3 Personas page in the web UI: hierarchy, unregistered personas,
      suggestions with accept and reject; `templ generate ./internal/ui`.

## 6. Verify

- [ ] 6.1 Run lift, suggestions and merges on a copy of the pilot instance
      outside the repository; report counts only (IDs before and after,
      suggestions, merges accepted).
- [ ] 6.2 `go test ./...`, `task lint`,
      `openspec validate add-persona-registry --strict`.
