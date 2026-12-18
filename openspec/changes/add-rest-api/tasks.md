# Tasks

## 1. Foundation

- [ ] 1.1 Add `danielgtaylor/huma/v2`; mount `humaecho` at `/api/v1` in
      `cmd_serve.go` behind the existing auth middleware.
- [ ] 1.2 Serve `/api/v1/openapi.json` and `/api/v1/docs`.
- [ ] 1.3 Problem-details error mapping from `pkg/apperror`; cursor
      pagination helper.
- [ ] 1.4 Test first: an operation with no access class fails the build test;
      a read-only token gets 403 on a write operation.

## 2. Read operations

- [ ] 2.1 Test first: instance list returns only instances the caller can
      see; a scoped token sees only its instance.
- [ ] 2.2 Instances, orgs, workspaces.
- [ ] 2.3 Artifacts, sections, features, value model, roadmap.
- [ ] 2.4 Key Results with delivering repositories.
- [ ] 2.5 Versions and diff; evidence; signals; AIM cycles; YAML export.
- [ ] 2.6 Parity test: each read operation matches its MCP tool on a fixture
      instance.

## 3. Write operations (needs route-changes-through-working-copy)

- [ ] 3.1 Test first: no REST operation changes live state; a PUT lands in
      the working copy.
- [ ] 3.2 Working copy: read, stage artifact, drop change, promote (approver
      only, 403 otherwise).
- [ ] 3.3 Evidence intake.

## 4. Signal intake (needs add-signal-inbox)

- [ ] 4.1 Test first: ingest from an unconfigured source returns 422.
- [ ] 4.2 `POST signals` and `POST signals/ingest`.

## 5. Documentation

- [ ] 5.1 `CONSTITUTION.md`, `apps/strategy-server/AGENTS.md`,
      `openspec/project.md`: the four interfaces as they are.
- [ ] 5.2 `task selfmodel:generate` if the self-model lists HTTP surfaces.
