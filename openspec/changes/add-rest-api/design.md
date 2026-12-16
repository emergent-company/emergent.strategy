# Design: REST API for strategy-server

## Context

MCP tool handlers in `internal/mcpserver` already call domain services
(`domain/*`) and check access through `internal/authz`. The web handlers in
`internal/handler` do the same. The REST API is a third adapter over the same
services, not a new layer.

## Decisions

### huma v2 on the existing Echo server

As the original constitution chose: `huma.Register` with typed input and
output structs, so validation and the OpenAPI document come from the same
types. Mounted with `humaecho` on the Echo instance in `cmd_serve.go`, so the
API shares the auth middleware, audit context, logging and `/health`.

### Versioned path, not header

`/api/v1/...`. A breaking change gets `/api/v2` alongside, not a header
negotiation. Boring and visible in logs.

### Resource layout

```
GET  /api/v1/instances
GET  /api/v1/instances/{id}
GET  /api/v1/instances/{id}/artifacts?type=
GET  /api/v1/instances/{id}/artifacts/{key}
GET  /api/v1/instances/{id}/artifacts/{key}/sections/{path}
GET  /api/v1/instances/{id}/features[/{fd}]
GET  /api/v1/instances/{id}/value-model
GET  /api/v1/instances/{id}/roadmap
GET  /api/v1/instances/{id}/key-results[/{kr}]        (with delivering repos)
GET  /api/v1/instances/{id}/versions[/{v}]
GET  /api/v1/instances/{id}/versions/{a}/diff/{b}
GET  /api/v1/instances/{id}/evidence
GET  /api/v1/instances/{id}/signals
GET  /api/v1/instances/{id}/aim/cycles
GET  /api/v1/instances/{id}/export                    (YAML)
GET  /api/v1/orgs, /api/v1/workspaces

# with the working copy and signal inbox
GET    /api/v1/instances/{id}/working-copy
PUT    /api/v1/instances/{id}/working-copy/artifacts/{key}
DELETE /api/v1/instances/{id}/working-copy/changes/{change}
POST   /api/v1/instances/{id}/working-copy/promote      (approver only)
POST   /api/v1/instances/{id}/signals                   (raise_signal)
POST   /api/v1/instances/{id}/signals/ingest            (ingest_signal)
POST   /api/v1/instances/{id}/evidence
```

Names follow the domain, not the MCP tool names.

### Access classification

Every operation is classified `read` or `write` at registration, and a test
fails when one is not (as `TestEveryToolIsClassified` and
`TestEveryWebRouteIsClassified` do). Unclassified means write, so a forgotten
operation is denied to read-only tokens rather than allowed.

### Parity with MCP

For each REST operation the handler calls the same service method as the
matching MCP tool. A table test lists the pairs and asserts both return the
same data for a fixture instance, so they cannot drift.

### Errors and pagination

huma's RFC 9457 problem details, with `pkg/apperror` codes and i18n keys in
an extension field. Lists take `limit` (default 50, max 500) and an opaque
`cursor`; responses carry `next_cursor`.

## Risks

- **Two surfaces to keep in step.** Mitigated by the parity test and by
  handlers holding no logic.
- **Writes before the working copy exists.** Avoided: write operations are not
  registered until `route-changes-through-working-copy` lands.
