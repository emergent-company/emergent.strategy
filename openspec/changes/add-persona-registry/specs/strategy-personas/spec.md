## ADDED Requirements

### Requirement: Persona Registry in the Graph

The decomposer SHALL key a registry persona that has an `id` by that `id`,
create `PersonaFamily` objects from `persona_families`, create `belongs_to`
and `variant_of` edges from the persona fields, create a feature's `serves`
edge from `persona_ref` without creating a persona object from that feature,
and create `performed_by` and `targets` edges from track definitions. Inline
personas SHALL decompose as before.

#### Scenario: Referenced persona

- **GIVEN** a registry persona `per-004` and two features that list
  `persona_ref: per-004`
- **WHEN** the instance is decomposed
- **THEN** there is one `Persona` object for `per-004` with two `serves` edges
- **AND** no persona object is created from either feature

#### Scenario: 2.38 instance unchanged

- **GIVEN** an instance with only inline feature personas and no registry IDs
- **WHEN** it is decomposed before and after this change
- **THEN** the persona objects, keys and edges are the same

### Requirement: Persona Hierarchy Query

`get_personas` SHALL return families, the personas in each family and the
definitions that use each persona, SHALL accept `family` and `kind` filters,
and SHALL list inline feature personas that are not in the registry grouped by
ID with every name seen and the number of features.

#### Scenario: Fragmentation visible

- **GIVEN** one inline persona ID used in three features under two names
- **WHEN** an agent calls `get_personas`
- **THEN** the unregistered section shows that ID once, with both names and a
  count of three

#### Scenario: Filter by kind

- **WHEN** an agent calls `get_personas` with `kind=buyer`
- **THEN** only buyer personas and their families are returned

### Requirement: Persona Merge

`merge_personas` SHALL rewrite every reference to the merged personas, in the
registry, in features and in track definitions, in one staged batch, and SHALL
keep each feature's own narratives when it turns an inline persona into a
reference. It SHALL NOT commit. With `dry_run` it SHALL report the changes
without staging.

#### Scenario: Merge across features

- **GIVEN** inline persona IDs `chair` in two features and `board-chair` in
  one feature, and a registry persona `per-001`
- **WHEN** `merge_personas` runs with `from: [chair, board-chair]` and
  `into: per-001`
- **THEN** one batch is staged that changes the three features
- **AND** each entry becomes `persona_ref: per-001` with its own
  `transformation_moment` kept
- **AND** the committed strategy is unchanged until a person promotes it

#### Scenario: Unknown target

- **WHEN** `merge_personas` runs with an `into` that is not a registry persona
- **THEN** it returns a structured error and stages nothing

### Requirement: Persona Lift and Merge Suggestions

`lift_personas` SHALL stage one registry persona per distinct inline persona
ID and rewrite the features to reference it. `suggest_persona_merges` SHALL
return merge and family suggestions with the rule that produced each, and
SHALL NOT change any artifact; accepting a suggestion SHALL stage a
`merge_personas`.

#### Scenario: Suggestion for one ID under two names

- **GIVEN** inline persona ID `secretary` named "Company Secretary" in one
  feature and "Board Administrator" in another
- **WHEN** an agent calls `suggest_persona_merges`
- **THEN** a suggestion names both and the rule "same ID, different names"
- **AND** no artifact changes

### Requirement: Persona Validation

Instance validation SHALL report an unresolved `persona_ref`, `family`,
`variant_of` or `target_personas` entry as an error, and SHALL warn on a
participant persona that is not `internal`, near-identical roles in one
family, a family with more than five personas, a feature with more than six
personas, and inline feature personas when the instance has a registry.

#### Scenario: Unresolved reference blocks the write

- **WHEN** a feature is staged with `persona_ref: per-099` and no such
  registry persona exists
- **THEN** validation reports the unresolved reference as an error
