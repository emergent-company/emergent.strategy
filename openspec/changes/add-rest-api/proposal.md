# Change: A REST API for strategy-server

## Why

**Decided by Nikolai, 2026-12-16: strategy-server must have a REST API.**

It was always the plan. The first constitution and the `add-strategy-server`
proposal (both 2026-05-04, `26d035c4`) gave the server four interfaces: MCP, a
REST API on Echo with `danielgtaylor/huma/v2` and a generated OpenAPI 3.1
document, a server-rendered web UI (templ and HTMX), and a small admin CLI.
Three were built. The REST API never was: huma has never been in `go.mod`,
and the constitution rewrite of 2026-05-15 (`2db24796`) dropped its section
without a decision to drop it. `apps/strategy-server/AGENTS.md` and
`openspec/project.md` still list huma.

**What the server offers today** (main, `b34d278`, 2026-12-16):

| Interface | State |
|---|---|
| MCP at `/mcp` | Every read and write the server has |
| Web UI | templ and HTMX pages; returns HTML, not data |
| Admin CLI | `server`, `db`, `import`, `token`, `memory` |
| JSON over HTTP | `/health` and two `/.well-known/*.json` documents only |

So anything that is not an MCP client has no way in. That rules out the
integrations the plan needs next: a figure from another system arriving as a
signal (`add-signal-inbox`, `ingest_signal`), CI and flowline reading which
Key Results a repository delivers, scripts and reports, and any frontend
other than the templ pages.

## What Changes

1. **A REST API under `/api/v1`**, on the same Echo server, built with huma v2
   (`humaecho`). The server publishes its OpenAPI 3.1 document at
   `/api/v1/openapi.json` and a reference page at `/api/v1/docs`.

2. **Same auth, same rules.** The existing middleware authenticates the
   request (Zitadel session or `est_` access token). Every operation checks
   access through `internal/authz`, the rules the web UI and MCP already use.
   A read-only token cannot call a write operation.

3. **Thin handlers over the domain services.** A REST operation calls the
   same domain service as the MCP tool that does the same thing, and holds no
   logic of its own. REST and MCP cannot drift apart in what they allow.

4. **Reads first.** Organisations and workspaces, instances, artifacts (list,
   get, one section), features, value model, roadmap and Key Results with
   their delivering repositories, versions with diff, evidence, signals, AIM
   cycles, and YAML export.

5. **Writes only through the working copy.** No REST operation changes the
   live strategy. Writes stage into the instance's working copy
   (`route-changes-through-working-copy`), and promotion stays with the
   instance approver. Signal intake (`ingest_signal`, `raise_signal`) and
   evidence intake are POST operations. Write operations land with or after
   those changes; until then the API is read-only.

6. **Errors as problem details** (RFC 9457, `application/problem+json`),
   mapped from `pkg/apperror`. Lists are paginated with `limit` and a cursor.

7. **Documentation tells the truth again.** The constitution, `AGENTS.md` and
   `openspec/project.md` describe the four interfaces as they are.

## Non-Goals

- **Replacing MCP.** MCP stays the interface for agents. REST is for programs
  that are not agents.
- **One operation per MCP tool.** Tools that exist for agents (guidance,
  agent routing, skill prompts) get no REST twin.
- **A JavaScript frontend.** The web UI stays templ and HTMX.
- **Webhooks, GraphQL or generated client SDKs.** The OpenAPI document is
  enough to generate a client.

## Impact

- Affected specs: `strategy-rest` (new). `strategy-mcp` already says MCP uses
  "the same auth middleware as the REST API"; that becomes true.
- Affected code: new `internal/api/` (huma registration, one file per area),
  `cmd_serve.go` (mount `/api/v1`), `go.mod` (huma v2), `pkg/apperror`
  (problem-details mapping).
- Depends on: `route-changes-through-working-copy` for write operations;
  `add-signal-inbox` for signal intake.
- Docs: `CONSTITUTION.md`, `apps/strategy-server/AGENTS.md`,
  `openspec/project.md`.
