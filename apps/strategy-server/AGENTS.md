<!-- OPENSPEC:START -->

# OpenSpec Instructions

These instructions are for AI assistants working in this project.

Always open `@/openspec/AGENTS.md` when the request:

- Mentions planning or proposals (words like proposal, spec, change, plan)
- Introduces new capabilities, breaking changes, architecture shifts, or big performance/security work
- Sounds ambiguous and you need the authoritative spec before coding

Use `@/openspec/AGENTS.md` to learn:

- How to create and apply change proposals
- Spec format and conventions
- Project structure and guidelines

Keep this managed block so 'openspec update' can refresh the instructions.

<!-- OPENSPEC:END -->

# strategy-server — AI Agent Instructions

## What This Is

`strategy-server` is a constitution-compliant Go backend serving the Emergent Strategy platform.
It is a **greenfield app** at `apps/strategy-server/` in the `emergent-strategy` monorepo.

**strategy-server code must not import `apps/epf-cli/`'s `internal/` packages** — Go
visibility rules forbid it across module boundaries anyway, which is why
strategy-server has its own `internal/memory/` client rather than reusing
epf-cli's. This is an architectural boundary, not a statement about epf-cli's
status: epf-cli itself is in maintenance mode (bug fixes only, no new
features) while strategy-server works toward parity, but it is still
actively maintained — see the root `AGENTS.md` and `CONSTITUTION.md` for the
full picture. Bug fixes to `apps/epf-cli/` are expected and welcome; this
line only says strategy-server's own code shouldn't reach into it.

## Where It Runs, and How To Deploy It

**Cloud Run**, GCP project `outblocks`, region `europe-west1`, against a
dedicated Cloud SQL Postgres (`STRATEGY_DB_MODE=standalone`). It shares the
project and an Artifact Registry repo with epf-cli's `epf-strategy` service
and nothing else — separate service, image, runtime service account, secrets
and concurrency group.

| Workflow | Trigger | Does |
|---|---|---|
| `.github/workflows/strategy-server-image.yaml` | push to `main` touching `apps/strategy-server/**` | Builds + pushes the image, prints the digest |
| `.github/workflows/strategy-server-deploy.yaml` | manual (`workflow_dispatch`) | Migrates, deploys, health-gates |

Deploy by **digest**, never a tag. Migrations run as a **pre-deploy Cloud Run
job**, never on container start — Cloud Run scales to N instances, so migrating
at boot races N containers against one schema.

Three things that are easy to get wrong:

- **Do not pass `--port`.** `config.go:95` reads `env:PORT`, which Cloud Run
  injects. The Dockerfile's `EXPOSE 8090` is a local-dev convention.
- **`ZITADEL_KEY_PATH` is a path**, so the Zitadel key is a mounted Secret
  Manager *volume*, not an env var.
- **`ZITADEL_CLIENT_ID` is not a secret** — it is a public identifier and is a
  plain env var.

**Known issue (#91): interactive Zitadel login does not work.** Introspection
sends `client_id` alone, which Zitadel rejects, and the error is collapsed into
a bare 401 while `ValidateProduction()` passes and `/health` returns 200.
Scoped `est_` access tokens are unaffected — they resolve before introspection
and never reach the IdP.

Full runbook, including rollback and token-holder client config:
**`docs/DEPLOYMENT.md`**.

## Local Development Setup

**One command to start everything:**

```bash
cd apps/strategy-server

# Postgres only (semantic features disabled — fastest)
task dev-up

# Postgres + Memory server (full semantic features)
task dev-up-full
```

This starts Docker containers, runs migrations, writes `.env.local`, and starts
the server on port 8090. The MCP endpoint is at `http://localhost:8090/mcp`.

### All dev tasks

| Task | What it does |
|------|-------------|
| `task dev-up` | Postgres + migrations + server on port 8090 |
| `task dev-up-full` | Same, plus Memory server for semantic features |
| `task dev-deps` | Start containers + write `.env.local`, don't start server |
| `task dev-down` | Stop containers, keep data |
| `task dev-reset` | Stop containers, remove volumes + `.env.local` (clean slate) |
| `task run` | Start server (auto-sources `.env.local` if present) |
| `task build` | Build production binary to `build/strategy-server` |

### Configuration

All config is via environment variables (see `config/config.go`). `task dev-up`
generates a `.env.local` file with sensible defaults. Key variables:

| Variable | Default | Purpose |
|----------|---------|---------|
| `PORT` | `8090` | HTTP listen port |
| `PGPORT` | `5433` | Postgres port (docker-compose maps 5433 -> container 5432) |
| `STRATEGY_DB_MODE` | `dev` | Database mode: `dev`, `standalone`, `shared` |
| `AUTH_ENABLED` | `false` | Enable Zitadel auth (disabled in dev) |
| `AIM_APPLICATION_VERSION` | `aim-cycle-v1` | Stable identifier for AIM's step shape, keys DBOS workflow recovery — bump only when the step sequence/gate positions change, and only after draining open gates (see `internal/aimdbos.DBOSEngineConfig.ApplicationVersion`) |
| `AIM_DBOS_RETENTION` | `720h` | How long to keep completed DBOS workflow records before reaping them (`0` disables the sweep) |
| `ABANDON_GATES_AFTER` | `1440h` | Release AIM runs left awaiting human review for longer than this (`0` disables) |
| `EPF_MEMORY_URL` | `http://localhost:8787` | Memory server URL |
| `EPF_MEMORY_PROJECT` | — | Memory project ID (set by `setup-memory.sh`) |
| `EPF_MEMORY_TOKEN` | — | Memory project token |
| `LLM_AUTH_MODE` | `api-key` | LLM auth mode: `api-key`, `vertex`, or `bedrock` (see LLM Provider Auth) |
| `LLM_MODEL` | `gpt-4o-mini` | Model name (`google/gemini-3.5-flash` for vertex, `eu.anthropic.claude-…` for bedrock) |
| `LLM_PROVIDER_URL` | — | OpenAI-compatible base URL (`api-key` mode only) |
| `LLM_API_KEY` | — | Static Bearer token (`api-key` mode only) |
| `LLM_VERTEX_PROJECT` | — | GCP project for Vertex AI (`vertex` mode) |
| `LLM_VERTEX_LOCATION` | `global` | Vertex AI location (`vertex` mode) |
| `LLM_BEDROCK_REGION` | — | AWS region for Bedrock, governs data residency (`bedrock` mode) |
| `LLM_MAX_TOKENS` | `8192` (bedrock) | Max response tokens. Required by Anthropic; optional for OpenAI-compatible providers |

### Docker services

| Service | Port | Purpose |
|---------|------|---------|
| `postgres` | 5433 | PostgreSQL 16 (user/pass/db: `strategy`) |
| `memory` | 8787 | emergent.memory server (requires `--with-memory`) |

The Memory server image is amd64-only. On Apple Silicon it runs via QEMU
emulation (`platform: linux/amd64` in docker-compose).

### LLM Provider Auth — READ THIS BEFORE DEPLOYING

The LLM layer (`internal/llm/`) drives server-orchestrated convergence and the
AIM cycle's `adapt_strategy` / `draft_assessment` skills. It is **optional** — if
unconfigured or unreachable, the server degrades to agent-orchestrated/formula
mode and never crashes. There are **three auth modes**, selected by `LLM_AUTH_MODE`:

| Mode | Credential | Wire format | Endpoint | When to use |
|------|-----------|-------------|----------|-------------|
| `api-key` (default) | Static Bearer token (`LLM_API_KEY`) | OpenAI chat/completions | `LLM_PROVIDER_URL` + `/v1/chat/completions` | OpenAI, Ollama, AI Studio, any OpenAI-compatible proxy |
| `vertex` | Google ADC (auto-refreshing OAuth token) | OpenAI chat/completions | derived from `LLM_VERTEX_PROJECT` + `LLM_VERTEX_LOCATION` | Production Google Cloud / Gemini on Vertex AI |
| `bedrock` | AWS SDK default chain (SigV4, auto-refreshing) | Anthropic Messages | derived from `LLM_BEDROCK_REGION` | Claude on AWS Bedrock, incl. EU data residency |

**These are genuinely different auth systems, not cosmetic variants.** `api-key`
mode sends one permanent static secret. `vertex` mode mints a short-lived
(~1h) OAuth token per request from Application Default Credentials, which the
oauth2 library refreshes transparently. `bedrock` mode signs each request with
SigV4 using credentials the AWS SDK resolves and refreshes — there is **no
static key in config** for either vertex or bedrock. Model naming differs too:
`models/gemini-3.5-flash` (AI Studio) vs `google/gemini-3.5-flash` (Vertex) vs
`eu.anthropic.claude-3-5-sonnet-20241022-v2:0` (Bedrock EU inference profile).

**Architecture — the `Provider` seam.** All three modes sit behind the
`llm.Provider` interface (`Chat`, `ChatWithFormat`, `Ping`, `Model`). Callers
depend only on that interface and the classified `*APIError` contract, so
adding a provider never touches a caller. The interface is deliberately shaped
to become an ADK `model.LLM` registration in the ADK v2 migration.

**Nil handling is load-bearing.** The LLM is optional, so every caller branches
on `provider != nil`. Assigning a typed nil pointer (e.g. a nil `*llm.Client`)
to a `Provider` yields a *non-nil* interface holding a nil pointer, which
defeats those checks and panics at the call site. Always nil-check the concrete
type before converting; `newLLMProvider` in `cmd_serve.go` is the single place
that does this correctly for all three modes.

**Why vertex is preferred for the server:** real IAM identity (least-privilege,
revocable, audited via Cloud Audit Logs) instead of a shared bearer secret, plus
per-project quotas and blast-radius isolation. A ban/denial on one Google project
does not affect a different, properly-governed Vertex project.

**Vertex mode requires valid ADC.** ADC is resolved by
`google.FindDefaultCredentials` with the `cloud-platform` scope. The credential
source depends on the environment — and this is the part that is easy to get
wrong:

- **Local dev:** `gcloud auth application-default login` (uses your personal
  user credentials — fine for dev, **not** acceptable for shared/prod).
- **Production / CI / Cloud Run:** a **dedicated service account** with the
  `roles/aiplatform.user` IAM role. On Cloud Run, attach the service account to
  the service; elsewhere set `GOOGLE_APPLICATION_CREDENTIALS` to its key file or
  use workload identity. **Never deploy on a developer's personal ADC.**

Config example (vertex):

```bash
LLM_AUTH_MODE=vertex
LLM_VERTEX_PROJECT=legalplant-dev
LLM_VERTEX_LOCATION=global
LLM_MODEL=google/gemini-3.5-flash
# No LLM_API_KEY / LLM_PROVIDER_URL needed.
```

**Bedrock mode requires an AWS principal entitled to the model.** Credentials
come from the AWS SDK default chain — instance role / IRSA, `AWS_PROFILE` with a
live SSO or STS session, or `AWS_ACCESS_KEY_ID` + `AWS_SECRET_ACCESS_KEY`. The
SDK owns SigV4 signing and credential refresh; there is no static key in app
config. Two things are easy to miss:

- The principal needs `bedrock:InvokeModel` on the target model ARN.
- The model must be **enabled for the account** in the Bedrock console under
  *Model access*. Entitlement is per-account and per-region, and a missing
  entitlement surfaces as `AccessDeniedException`, not as "model not found".

`LLM_BEDROCK_REGION` governs **data residency** — pick an EU region (e.g.
`eu-central-1`) when that is a requirement. Cross-region inference profiles are
prefixed by geography (`eu.anthropic.…`) and keep inference inside that
geography.

Config example (bedrock, EU residency):

```bash
LLM_AUTH_MODE=bedrock
LLM_BEDROCK_REGION=eu-central-1
LLM_MODEL=eu.anthropic.claude-3-5-sonnet-20241022-v2:0
# Optional: LLM_MAX_TOKENS=8192 (Anthropic requires a bound; this is the default)
# No LLM_API_KEY / LLM_PROVIDER_URL needed.
```

**To verify Bedrock access without running the full server**, use the live
smoke test in `internal/llm/bedrock_live_test.go`. It needs only AWS
credentials — no Postgres, no Memory server, no migrations:

```bash
export LLM_BEDROCK_LIVE_TEST=1
export LLM_BEDROCK_REGION=eu-central-1
export LLM_MODEL=eu.anthropic.claude-3-5-sonnet-20241022-v2:0
go test ./internal/llm/ -run TestBedrock_LiveSmokeTest -v
```

It runs `Ping` (cheap, isolates entitlement from generation) followed by a
real `Chat` call, and classifies a failure as either an entitlement problem
(missing `bedrock:InvokeModel`, or the model not enabled for the account
under *Model access* — both surface as the same `AccessDeniedException`) or a
credential-resolution failure (the request never reached AWS). Skipped by
default; every other Bedrock test in that package runs against a fake
invoker and has never made a real network call.

**Structured output on Bedrock is instruction-based.** The Anthropic Messages
API has no native `response_format`, so `FormatJSON` appends a JSON-only
instruction to the system prompt. This is an enforcement *hint*, not a
guarantee — skillexec's existing validation-and-repair retry loop is what makes
it reliable. Do not assume the first response parses.

**Boot preflight + health:** on startup `setupLLM` makes one live `Ping` call and
logs `preflight ok` (or a loud, classified error). `/health` live-probes the LLM
on each check and reports `llm: ok` / `degraded` (degraded does not fail overall
health, since LLM is optional).

Classified failures state the exact remediation:

- **Vertex 403** — an IAM/ADC problem (`roles/aiplatform.user` missing or ADC
  expired), **not** a project ban.
- **Bedrock `AccessDeniedException`** — missing `bedrock:InvokeModel` permission
  or model access not enabled for the account.
- **Bedrock credential-resolution failure** — the request never reached AWS.
  Reported as access-denied (not "unknown") so it is not mistaken for a
  transient fault; the remediation lists the credential sources to try.

## Build & Test

```bash
cd apps/strategy-server

# Build
task build

# Run (auto-sources .env.local)
task run

# Tests (requires running Postgres — start with task dev-deps first)
task test

# Unit tests only (no DB required)
go test ./pkg/... ./internal/audit/... ./internal/agent/... ./internal/embedded/...

# Lint
task lint
```

## Bumping the canonical version

A canonical release changes more than the files under `internal/embedded/`. Work
through this list, in this order:

1. Check out the canonical release in a real clone (a `git worktree` yields an empty
   integrity manifest), set `.epf-canonical-version` to its commit, and run
   `task sync-embedded CANONICAL_EPF_PATH=<clone>`. The script ends with the UI
   coverage gate (below); do not skip it for a real bump.
2. **UI pages.** Every page must show every property its schema defines, or say
   it has no view for it (`StoredNotShown`). The gate is
   `internal/handler/schema_coverage_test.go`:
   - `TestEverySchemaIsClassified` fails for an embedded schema that is in neither
     `schemaPages` nor `schemasWithoutAPage`. Add it, and give its artifact a view.
   - `TestEveryPageShowsEveryStringOfItsSchema` renders a payload built from each
     schema and fails for every string the page drops. Show the field (a reader in
     `internal/handler`, a view in `internal/ui`, then `templ generate ./internal/ui`),
     or, only for something a page must not show, add it to `markersNotShown` with the
     reason. An enum, number or boolean carries no marker, so give it a test of its own.
3. **Templates.** `TestEmbeddedTemplatesMatchTheirSchemas` fails when a template no
   longer validates. Canonical's known gaps are listed in that test; a gap that
   reaches zero must move to the enforced list.
4. **Decomposer, MCP readers, export and import.** Run the whole suite: the decompose,
   mcpserver and portfolio tests read the same schemas.
5. If an MCP tool changed, `task selfmodel:generate`. If `epf-cli` reads the changed
   artifact, run `apps/epf-cli/scripts/sync-embedded.sh` and its tests too.

## CSS Build — Critical Rules

The Tailwind CSS build **must** run from `apps/strategy-server/`, not from inside `web/`.

```bash
# CORRECT — always use task css
cd apps/strategy-server && task css

# CORRECT — manual equivalent (note: cd to apps/strategy-server first)
cd apps/strategy-server && node web/node_modules/.bin/tailwindcss -i web/base.css -o web/staticfiles/static/css/app.css --minify

# WRONG — running from inside web/ only scans base.css, produces ~73KB truncated output
cd apps/strategy-server/web && node node_modules/.bin/tailwindcss -i base.css -o ...
```

**CSS size is a correctness signal:**
- ~168KB = correct (Tailwind scanned all `.templ` + `.go` source files)
- ~73KB = wrong working directory (only `base.css` was scanned)

**After any CSS change, rebuild the binary** — `app.css` is `go:embed` compiled in:

```bash
cd apps/strategy-server && task css && go build -o /tmp/strategy-server . && /tmp/strategy-server server
```

**`@source inline(...)` in `base.css` is for two legitimate cases:**
1. **go-daisy shell component classes** — `AppShell`, `Sidebar`, `Navbar` live in the Go module
   cache and emit classes like `px-2.5`, `space-y-0.5`, `min-h-10`, `size-4.5`, `max-lg:hidden`
   that Tailwind cannot scan. These are safelisted in `base.css`.
2. **Opacity/modifier variants** — e.g. `bg-primary/10`, `text-base-content/50` used with
   go-daisy tokens that aren't in our source files.

Never use it to compensate for a wrong build path. If a class is used in our own `.templ`
files, fix the build path — don't safelist it.

## Architecture

Four-phase build order — do not start the next phase until the exit gate is met:

| Phase | Status | Description |
|-------|--------|-------------|
| Phase 1 | **Complete** | Foundation: scaffolding, day-one patterns, capability specs |
| Phase 2 | **Complete** | MCP server — 141 tools, auth, semantic engine, versioning, GitHub sync |
| Phase 3 | **In progress** | HTMX web UI — dashboard enrichment, AIM pipeline, tool filtering |
| Phase 4 | Not started | Inline AI in web UI |

### Phase 2 status

- **2a (Memory integration):** Complete — docker-compose, memory client, semantic
  service wiring, async ingestion pipeline, dual-layer graph (artifact + decomposed)
- **2b (Auth + multi-tenant):** Complete — Zitadel introspection, user/org model,
  auth middleware, org MCP tools
- **2c (Tool parity):** Complete — MCP tool parity (`self-model.json` lists the tools), agent routing, knowledge base
- **2d (Integration tests):** In progress — E2E tests for semantic tools (mocked Memory),
  org lifecycle, ingest pipeline, full agent workflow. Remaining: multi-tenant isolation,
  documentation
  - **2e (Schema registry + versioning + GitHub sync + GitHub connect OAuth):** Complete — schema registry with
  DB + embedded fallback, strategy versioning (publish/list/get/diff/restore), GitHub
  App write-back (branch + commit + PR), decomposer field reconciliation.
- **AIM lifecycle:** Complete — `domain/aim/` package (assessment, calibration, apply),
  orchestrated AIM cycles with SSE progress streaming, heartbeat-driven cycle proposals,
  evidence ingestion pipeline, autonomous skill execution.
- **Ripple coherence:** Complete — signal detection, convergence loop, equilibrium
  scoring, authority tiers, auto-versioning on equilibrium.
- **Tool filtering:** Complete — 14 categories, default core-only visibility,
  `list_tool_categories` and `set_tool_filter` meta-tools.
- **Self-model publication:** Complete — `internal/selfmodel/` generates a
  machine-readable description of the tool catalogue, EPF phases/artifacts,
  and navigation graph from the live sources (never hand-copied), committed
  at `self-model.json` and served at
  `GET /.well-known/strategy-server-selfmodel.json`. Drift check:
  `task selfmodel:check` (wired into `task check`). Regenerate with
  `task selfmodel:generate` after any tool/category/phase/screen change.
  See `openspec/changes/establish-agent-contract` §3.

### Phase 3 status

- **Dashboard enrichment:** Complete — global dashboard cards show north star vision,
  health indicators, coherence score, signal counts, evidence, versions.
- **Execution dashboard:** Complete — strategic focus section with north star banner,
  strategic bets, health summary sidebar.
- **AIM pipeline UI:** Complete — cycle stepper, draft review flow, run panel with
  SSE streaming, proposal cards with approve/defer/dismiss.
- **FIRE phase UI:** Complete — track dashboards, feature detail, value model detail,
  definition detail, canonical definition installer.
- **READY phase UI:** Complete — artifact views for all 7 READY artifacts, bootstrap
  draft actions with generating indicators.

## Tech Stack

| Concern | Library |
|---|---|
| Language | Go 1.26 |
| Database | PostgreSQL 16 via `uptrace/bun` + `jackc/pgx/v5` |
| HTTP | Echo v4 + `danielgtaylor/huma/v2` |
| CLI/Config | `alexflint/go-arg` |
| Migrations | `pressly/goose/v3` embedded SQL (numbered, in `internal/database/migrations/`) |
| Logging | `log/slog` JSON |
| UUIDs | `google/uuid` |
| MCP | `mark3labs/mcp-go` |
| AIM orchestration engine | `dbos-inc/dbos-transact-golang` (`internal/aimdbos/`) — durable workflow execution, replaced ADK (`internal/aimadk`, removed) per `openspec/changes/adopt-dbos-dynamic-aim` |
| Auth | Zitadel OIDC introspection (`internal/auth/`) |
| Semantic graph | emergent.memory REST API (`internal/memory/`) |
| Templates | `a-h/templ` (Phase 3) |
| UI components | `emergent-company/go-daisy` (Phase 3) |

## Day-One Patterns (never skip)

All three patterns are installed from day one and must be used in every service method and handler:

### 1. i18n — `internal/langs`

```go
msg := langs.T(ctx, "workspace.not_found")
```

Never hard-code user-facing strings outside `internal/langs/langs.go`.

### 2. Audit — `internal/audit`

```go
audit.FromContext(ctx).Write(ctx, audit.Entry{
    EntityType: "workspace",
    EntityID:   ws.ID,
    Action:     "create",
    Source:     audit.SourceFromContext(ctx),
    ActorID:    audit.ActorFromContext(ctx),
})
```

### 3. Auth — `internal/web/middleware.go`

```go
user := web.UserFromContext(ctx)  // never nil after auth middleware
```

In dev mode (`AUTH_ENABLED=false`), a synthetic dev user is injected.
In production, Bearer tokens are introspected via Zitadel OIDC.

## Package Rules

- `domain/<capability>/` — pure domain logic. `*bun.DB` passed to constructor.
- `internal/database/` — DB connection, migrations, `TestDB(t)`.
- `internal/mcpserver/` — MCP tool registration. No business logic.
- `internal/auth/` — Zitadel introspection client with caching + circuit breaker.
- `internal/memory/` — emergent.memory REST API client.
- `internal/agent/` — Task routing and domain knowledge base.
- `pkg/apperror/` — typed errors. Define sentinel `var` at package level.
- Cross-package imports: `mcpserver → domain → (nothing)`.

## Error Code Ranges

- `100xxx` — generic
- `110xxx` — workspace
- `111xxx` — strategy instance
- `112xxx` — mutation/authoring
- `113xxx` — semantic engine

## Key Files

| File | Purpose |
|------|---------|
| `main.go` | go-arg subcommand dispatch |
| `cmd_serve.go` | Echo server wiring (services, middleware, MCP mount) |
| `cmd_db.go` | Migration runner |
| `cmd_import.go` | Local EPF instance import. `--dry-run` prints what a re-import would add, change and remove, and writes nothing. A re-import refuses, unless `--force`, to discard edits made on the server or staged changes |
| `config/config.go` | Config struct (env vars, defaults) |
| `scripts/dev-setup.sh` | One-command local dev environment |
| `docker-compose.yml` | Postgres + Memory containers |

### Domain services

| Package | Purpose |
|---------|---------|
| `domain/workspace/` | Workspace CRUD |
| `domain/instance/` | Strategy instance lifecycle |
| `domain/strategy/` | Artifact CRUD, mutations, batches, derived reads |
| `domain/semantic/` | Semantic graph via Memory (search, contradictions, scenarios) |
| `domain/ingest/` | Async ingestion pipeline (mutations -> Memory graph) |
| `domain/user/` | User identity (EnsureUser, GetByID, GetBySub) |
| `domain/org/` | Organisation management (create, invite, membership) |
| `domain/pack/` | Skill pack installation and resolution |
| `domain/app/` | Strategy app platform |
| `domain/schema/` | Schema registry (DB + embedded fallback) |
| `domain/version/` | Strategy versioning (publish/list/get/diff/restore) |
| `domain/sync/` | GitHub sync (RepoWriter interface, sync log) |
| `domain/ripple/` | Ripple coherence engine (signals, propagation, convergence, equilibrium) |
| `domain/aim/` | AI-assisted AIM cycle (trigger evaluation, draft assessment/calibration/apply, cycle snapshots, orchestrated cycle workflow) |
| `domain/heartbeat/` | Background heartbeat ticker, trigger evaluation, cycle proposals (pending/approved/deferred/expired lifecycle) |
| `domain/evidence/` | Evidence ingestion and management — first-class artifacts stored in strategy_artifacts + Memory |
| `domain/skillexec/` | Autonomous skill execution engine (context building, LLM calls, chunk-based validation) |
| `domain/skillrun/` | Skill run ledger — execution history and LLM token usage tracking |
| `domain/activity/` | Activity stream — event sourcing for instance-level lifecycle events |
| `domain/watchdog/` | Instance health monitoring (stale artifacts, orphans, coherence issues) |

### Internal packages

| Package | Purpose |
|---------|---------|
| `internal/database/` | DB connection, migrations, `TestDB(t)`, `TestDBWithDSN(t)` |
| `internal/mcpserver/` | MCP tools (one `register_*.go` per area, plus `server.go`), tool category filter (14 categories); `self-model.json` lists every tool |
| `internal/verdict/` | Shared validation verdict envelope (`ok`/`summary`/`counts`/`findings`) returned as `structuredContent` by the five validation tools. Wire names are a cross-repo contract — see "Validation Verdict Envelope" |
| `internal/selfmodel/` | Generates the published self-model (tool catalogue, EPF phases/artifacts, navigation) from live sources — never hand-copied. `cmd/genselfmodel` regenerates the committed `self-model.json` |
| `internal/navigation/` | Navigation graph — screens, tabs, routes, breadcrumbs (single source of truth for web UI) |
| `internal/handler/` | Web UI handlers — HTMX rendering, RenderTriple pattern, graph-driven route registration |
| `internal/ui/` | Templ components for all web pages (dashboards, phases, AIM pipeline, evidence) |
| `internal/pipeline/` | Post-commit pipeline (ripple analysis, Memory ingestion, validation) |
| `internal/auth/` | Zitadel OIDC introspection + PostgreSQL cache |
| `internal/memory/` | emergent.memory REST API client (7 files) |
| `internal/agent/` | Task routing (`get_agent_for_task`) + domain knowledge base (30 topics) + the embedded answering rules (`answering_rules.md`) |
| `internal/embedded/` | go:embed EPF schemas, templates, agents, skills, field manifest |
| `internal/github/` | GitHub App client (JWT, installation tokens, Git tree API) |
| `internal/web/` | Auth + audit + lang middleware |
| `internal/audit/` | Audit context contract |
| `internal/langs/` | i18n translations |
| `internal/skillrunner/` | Script skill subprocess execution |
| `internal/epfimport/` | Shared YAML parsing pipeline (filesystem + in-memory); used by CLI import and GitHub import |
| `pkg/orchestration/` | Engine-agnostic contract (`EngineAPI`, `Run`, `StepLog`) — no concrete engine; `internal/aimdbos` is the current implementation |
| `internal/aimdbos/` | DBOS-backed AIM cycle engine (`DBOSEngine`) — durable execution, human gates via `dbos.Send`/`Recv`, retry via `ForkWorkflow`, dynamic per-instance step planning, retention sweep. Replaced `internal/aimadk` (ADK-backed, removed) per `openspec/changes/adopt-dbos-dynamic-aim` |
| `internal/adk/` | Generic ADK Go v2 session-store infra (`SessionStore`), kept for whichever engine the authoring bot chooses (baseline open question 6, still open) — no longer AIM-specific since the DBOS cutover |
| `internal/domain/` | Shared struct definitions with bun tags |
| `internal/index/` | Strategic relationship index derivation |

### Answering guidance: two layers — read before editing the rules

`get_outline` for a whole instance leads with `guidance`. It has two layers, and
what goes in which is a rule, not a preference:

| Layer | Lives in | Reaches the client as |
|---|---|---|
| General rules for answering from any company's strategy | `internal/agent/answering_rules.md`, embedded (`agent.AnsweringRules()`) | `guidance.how_to_answer` |
| One company's own rules: vocabulary it forbids, audience, how decisions are dated, format | The instance, as a **prompt skill named exactly `answering-rules`** in a pack, installed with `install_pack` | `guidance.company_rules`, cut at 8,000 characters and flagged when cut |

- **The general layer names no company, customer or competitor.** Anything that
  belongs to one company goes in that instance's pack, never in this repo. The
  OpenSpec requirement states it; no test can check it, so reviewers hold the text
  to it.
- **The skill name is a contract.** `reservedSkillNames()` in
  `internal/mcpserver/guidance.go` publishes it through `describe_pack_format`,
  because a pack author cannot find it anywhere else. The prompt is guidance for
  the reader and is never run.
- **Why the outline and not the instructions.** The server instructions are held
  under 5,000 characters (a test), the general rules need about 4,000, and nothing
  tells an agent to fetch an installed skill. The outline is the first call of every
  answer. In the one comparison made (one run each), guidance placed after the
  listing was followed less than guidance placed before it, so it comes first.
- **Packs are not read from the instance's GitHub repo.** They are installed per
  environment, survive a re-import, and are deleted with the instance. See
  `docs/DEPLOYMENT.md` section 8.
- **Change the general rules by measuring, not by reading.** Run a question bank
  end to end with `scripts/eval/bank_eval.py`. Two identical runs differ by a
  standard deviation of about 4 points on 136, so a difference under about 8 on
  one run means nothing. Write rules from failure *types* (codes in the body,
  stopping at a cut section, rounded dates), not from the facts of one company's
  bank, or the result only describes that bank. Spec: `strategy-mcp`, "Answering
  Guidance In The Outline".

### Memory isolation model — read before touching ingest, search or purge

The emergent.memory graph is a **derived copy of Postgres**, never a source of
truth. One Memory project serves a whole deployment, so isolation between
instances is something this server enforces; Memory does not. Design and
invariants: `openspec/changes/fence-memory-graph-per-instance/`.

- **Ownership.** Every object ingest writes carries the label
  `instance:<uuid>`, the property `instance_id`, a layer label
  (`layer:artifact` or `layer:decomposed`) and, for framework content,
  `integrity:<class>` plus `integrity_class`. Relationships carry `instance_id`.
- **Keys.** `domain/ingest/keys.go` is the only place Memory keys are built:
  `<first 8 hex of the instance uuid>/<key>`. A key that would pass Memory's
  128-character limit is shortened with a `~<hash>` suffix and the original is
  kept in `source_key`. The 8-character prefix is unique across all instances,
  soft-deleted ones included (unique index in migration 045); instance creation
  retries with a new UUID on a collision.
- **Manifest.** `memory_projection` lists, per instance, the object keys and
  relationship tuples the last *complete* ingest wrote. An ingest writes
  everything, replaces the manifest in one transaction, then deletes what fell
  out of it. A failed ingest leaves the old manifest in force.
- **One read path.** `domain/semantic/scope.go`. An object is visible to an
  instance only if it has the instance's label, the matching `instance_id`
  property **and** its key is in the manifest. Every semantic read
  (`search_strategy`, `get_neighbors`, `detect_contradictions`, lifecycle
  enrichment, scenario evaluation) goes through it. An instance with no manifest
  gets `ErrGraphNotReady`, never another instance's data. Do not call
  `Client().ListObjects/Search/Expand` from a read path; an architecture test
  guards the named semantic calls, not every call.
- **Framework content is excluded from reads.** Objects whose `integrity_class`
  is `canonical_reference`, `unmodified_template` or `packaged_default` are in
  the graph (so the projection stays exact) but are dropped by `search_strategy`,
  `get_neighbors` and `detect_contradictions`. A new read that forgets the filter
  leaks them: use `isFrameworkObject`.
- **Triggers.** Every writer of `strategy_artifacts` / `strategy_relationships`
  calls `internal/changemark` once per operation (inside its transaction when it
  has one), which sets `memory_dirty_since` and bumps `memory_change_seq`, then
  tells ingest after commit. The mark is durable: if the notification is lost the
  heartbeat (`RepairMemoryDrift`) re-enqueues dirty instances, instances that
  never ingested (`memory_generation = 0`), and owed purges. An ingest clears the
  dirty flag only if `memory_change_seq` did not move while it ran.
- **Deletion.** `delete_instance` and `delete_workspace` soft-delete and notify;
  ingest purges asynchronously under the instance lock (objects by owner label,
  `scenario-<uuid>-*` branches, manifest rows) and records `memory_purged_at`.
  The purge always asks Memory what the instance owns, so objects left by an
  interrupted first ingest are removed too.
- **Scenarios.** Branch names carry the owner (`scenario-<uuid>-...`); evaluate,
  commit and discard answer "not found" for any other branch. `commit_scenario`
  is a dry run: it never sends `execute:true`, because a real merge would copy
  other instances' objects into main.
- **Sweep.** `strategy-server memory sweep [--apply]` (CLI only, on a host with
  database access) removes objects no instance accounts for. Dry run by default.
- **Ingest outside the server.** `epf ingest` / `epf sync` of `epf-cli` write
  with the old unscoped keys and must never target a strategy-server project.

### Database migrations

Migrations in `internal/database/migrations/` (numbered; add a row here with each new one):

| Migration | Purpose |
|-----------|---------|
| `001_initial.sql` | Workspaces, instances, mutations, artifacts, relationships |
| `002_strategic_index.sql` | Strategic index for derived reads |
| `003_installed_skills.sql` | Skill pack installation tracking |
| `004_strategy_apps.sql` | App platform tables |
| `005_users.sql` | User identity table |
| `006_orgs.sql` | Organisation table |
| `007_org_memberships.sql` | Org membership (role-based) |
| `008_org_invitations.sql` | Email invitations |
| `009_auth_cache.sql` | Token introspection cache |
| `010_add_org_id.sql` | Org FK on workspaces |
| `011_schema_registry.sql` | Schema registry + instance schema_version/dialect |
| `012_strategy_versions.sql` | Strategy versions (JSONB snapshots) |
| `013_github_sync_log.sql` | GitHub sync log (branch, PR, status tracking) |
| `014_sync_status_and_fks.sql` | Memory sync status + created_by FK constraints |
| `015_ripple_signals.sql` | Ripple signals table + batch_metadata column |
| `016_ripple_convergence.sql` | Ripple config, convergence runs, version metadata enrichment |
| `017_enrich_orgs.sql` | Org enrichment fields (org_number, country, website, twentyfirst_id) |
| `018_memory_sync_counts.sql` | Memory sync object/edge counts on instances |
| `019_memory_decomposed_counts.sql` | Memory decomposed object/edge counts |
| `020_instance_cascade_delete.sql` | Cascade delete for instance cleanup |
| `021_aim_cycle_index.sql` | Index on strategy_versions(instance_id, source) for AIM cycle queries |
| `022_orchestration_runs.sql` | `orchestration_runs` table + index on (workflow_name, concurrency_key, status) |
| `023_heartbeat_signals.sql` | `heartbeat_signals` table — persistent trigger events per instance |
| `024_cycle_proposals.sql` | `cycle_proposals` table — AIM cycle proposals with status/snooze lifecycle |
| `025_strategy_activities.sql` | Activity stream event log |
| `026_skill_runs.sql` | Skill execution ledger + LLM token usage |
| `027_proposal_dismissed_status.sql` | Add dismissed status to cycle proposals |
| `028_mutation_staging_status.sql` | Staging status for mutations |
| `029_memory_content_hash.sql` | Content hash on instances for Memory ingest dedup |
| `030_github_sync_tracking.sql` | `github_commit_sha` + `github_branch` on strategy_instances |
| `031_github_sync_log_direction.sql` | `direction` + `source` columns on github_sync_log; adds `closed` status |
| `032_github_user_token.sql` | `github_access_token` (nullable TEXT) on users — stores per-user GitHub OAuth token for connect flow |
| `033_github_commit_date.sql` | Authored date of the last synced commit per instance |
| `034_adk_sessions.sql` | ADK Go v2 session persistence (superseded — see 039) |
| `035_adk_run_metadata.sql` | ADK engine's cross-run bookkeeping table (superseded — see 039) |
| `036_drop_orchestration_runs.sql` | Drops the legacy pg-backed engine's run table, replaced by 035 |
| `037_adk_session_retention.sql` | `session_reaped_at` on ADK run metadata (superseded — see 039) |
| `038_dbos_foundation.sql` | `dbos` schema + `aim_cycle_runs` — DBOS-backed engine's cross-run bookkeeping |
| `039_drop_adk_tables.sql` | Drops `adk_run_metadata` (AIM's own table) on the ADK→DBOS cutover; keeps `adk_sessions` and friends, which back the unrelated, still-generic `internal/adk.SessionStore` |
| `040_aim_cycle_runs_replan.sql` | `replan_requested` flag backing `DBOSEngine.Replan`'s mid-cycle re-plan signal |
| `041_aim_cycle_runs_dbos_workflow_id.sql` | `dbos_workflow_id` on `aim_cycle_runs` |
| `042_instance_consumer_repos.sql` | `instance_consumer_repos` — repos that *consume* an instance (submodule mounts), distinct from `strategy_instances.github_repo`, which is its single *home* (sync source and AIM push target) |
| `043_access_tokens.sql` | `access_tokens` — long-lived credentials for non-interactive MCP clients. Only an Argon2id hash is kept, plus a clear 8-character prefix that selects candidates before any hashing |
| `044_mutation_source_mcp_token.sql` | Allows `mcp_token` as a `strategy_mutations.source`, so writes by token-authenticated callers are audited apart from internal `mcp` traffic |
| `045_memory_projection.sql` | `memory_generation`, `memory_dirty_since`, `memory_change_seq`, `memory_purged_at` on `strategy_instances`; `memory_projection` (the per-instance manifest of Memory keys); unique index on `left(id::text, 8)` (Memory key prefix); resets `memory_content_hash` so every instance re-ingests once |
| `046_artifact_integrity.sql` | `integrity_class`, `integrity_ref`, `integrity_checked_with` on `strategy_artifacts`: marks unmodified canonical content (definitions, templates, packaged value models). NULL class = authored; `integrity_checked_with` tells authored from never-classified and names the manifest used. 045 belongs to the fence change |

### Home repo vs consumer repos — do not conflate these

`strategy_instances.github_repo` is the instance's **source of truth**:
`domain/sync` imports EPF YAML from it and AIM auto-push opens pull requests
against it. It is one value because there can only be one source.

Consumption is many-to-one — an instance is mounted as a submodule into
sibling repos — and lives in `instance_consumer_repos`. Use
`register_consumer_repo`, never `update_instance`, to make a repo
discoverable. Writing a consumer's slug into `github_repo` silently retargets
sync and AIM auto-push at that repo; that is not hypothetical, it is what
happened to the "Emergent Strategy" instance before migration 042.

`find_instance_by_repo` searches both and reports `match_type` as `home` or
`consumer`, so callers can tell which relationship they have.

## MCP Server

The server exposes its MCP tools at `/mcp` (all listed in `self-model.json`), organized into
14 categories with context-aware filtering. By default only the `core` category is visible; clients
call `list_tool_categories` and `set_tool_filter` to activate additional categories.

Counts below are verified against `internal/mcpserver.ToolCategories` directly
(also published live at `GET /.well-known/strategy-server-selfmodel.json`),
not maintained by hand in this table.

| Category | Count | Examples |
|----------|-------|---------|
| core | 14 | `get_agent_for_task`, `list_workspaces`, `find_instance_by_repo`, `health_check`, `commit_batch`, `search_strategy` |
| strategy | 12 | `get_product_vision`, `get_personas`, `get_roadmap`, `get_coverage_analysis` |
| features | 16 | `create_feature`, `update_feature`, `list_artifacts`, `add_relationship` |
| authoring | 6 | `update_north_star`, `update_strategy_formula`, `update_roadmap` |
| work | 7 | `list_work_packages`, `create_work_package`, `approve_work_package`, `transition_work_package` |
| aim | 13 | `draft_aim_assessment`, `draft_aim_calibration`, `aim_start_cycle`, `list_aim_cycles` |
| ripple | 11 | `coherence_check`, `list_signals`, `get_equilibrium_status`, `propose_change` |
| evidence | 5 | `ingest_evidence`, `list_evidence`, `get_evidence`, `update_evidence`, `link_evidence` |
| semantic | 6 | `detect_contradictions`, `get_neighbors`, `run_scenario` |
| validation | 8 | `validate_artifact`, `validate_with_plan`, `export_report` |
| admin | 29 | `scaffold_instance`, `publish_version`, `sync_to_github`, `update_instance`, `register_consumer_repo`, `list_consumer_repos`, `create_org` |
| knowledge | 10 | `list_schemas`, `get_template`, `get_agent`, `get_skill` |
| packs | 11 | `install_pack`, `run_skill`, `run_app`, `scaffold_skill` |
| observability | 9 | `list_activities`, `list_skill_runs`, `get_llm_usage`, `list_cycle_proposals` |

### Choosing categories in the URL

Clients that do not re-fetch `tools/list` after `tools/list_changed` (Claude Desktop and
Claude Code through `mcp-remote`) can name categories in the URL instead:
`http://localhost:8090/mcp?categories=admin,authoring`. The named categories, plus `core`,
are visible from the first `tools/list` of every session opened through that URL, including
after a reconnect. `all` shows every tool (about 150, which costs context); unknown names are
ignored and logged once per name as a warning; `set_tool_filter` adds to the URL categories.
The parameter shapes the list only: a read-only credential still sees no write tools and is
refused every write.

```json
"strategy-server": {
  "command": "npx",
  "args": ["mcp-remote", "http://localhost:8090/mcp?categories=admin,authoring,validation"]
}
```

### Validation Verdict Envelope — `isError` is not "the subject is bad"

Five tools render a *judgement* rather than returning data:
`validate_artifact`, `validate_instance`, `validate_relationships`,
`validate_with_plan`, `check_content_readiness`. Each returns the same
envelope as `structuredContent` and publishes it via `outputSchema`
(`internal/verdict`, wired in `internal/mcpserver/verdict_tools.go`):

```json
{
  "ok": false,
  "summary": "132 of 185 artifacts invalid",
  "counts": {"error": 132, "warning": 0, "info": 0, "checked": 185},
  "findings": [
    {"severity": "error", "key": "fd-001", "rule": "schema.required",
     "path": "/name", "message": "at '/name': missing property 'name'"}
  ]
}
```

Rules, in order of how easy they are to get wrong:

1. **Never set `isError` because the subject is invalid.** `isError` means the
   *call* could not be performed. `validate_instance` is a query — dashboards
   and surveying agents legitimately ask "what is the validation state?" and
   must get an answer whatever it is. A malformed `instance_id` is `isError`;
   132 invalid artifacts is not.
2. **Always set `severity` explicitly.** `opencode-harness` treats an absent
   severity as blocking, so an unset warning becomes someone's failed build.
   `verdict.New` normalises a missing one to `error` as a backstop.
3. **`ok` is advisory, not a gate.** It is `counts.error == 0` and nothing
   more. On an instance with a tolerated backlog it is permanently `false` and
   carries no signal — `f0c81e00` is 132/185 invalid today. Consumers with a
   real threshold baseline `findings` on `(key, rule, path)` and act on new
   ones. Tool descriptions must say this; do not write one that implies `ok`
   is a universal pass/fail.
4. **Rule ids are a public contract.** `schema.*`, `relationship.*`,
   `readiness.*`. Consumers baseline on them, so renaming one breaks them as
   surely as deleting a field. The `schema.*` suffix comes from the JSON
   Schema keyword (`required`, `type`), which is stable vocabulary.
5. **Do not extend the envelope per tool.** Its only value is being identical
   everywhere. Tool-specific detail (`validate_with_plan`'s fix plan,
   `validate_instance`'s per-artifact results) stays in the text content,
   which is unchanged from before the envelope existed.
6. **`health_check` has no verdict, deliberately.** It reports completeness,
   not a judgement; an `ok` for it would mean the server defining "healthy",
   which is the consumer's threshold to set.

The wire names (`ok`, `summary`, `findings[].{severity,key,rule,message}`) are
a cross-repo contract consumed by `opencode-harness`
(`internal/provider/verdict.go`) and requested of `emergent.memory` (#586).
Add fields freely; never rename these.

Findings are produced in `internal/embedded/validator.go` from the structured
`jsonschema.ValidationError` — `InstanceLocation` and `ErrorKind.KeywordPath()`
— never by parsing a rendered message. `ValidationResult.Errors` keeps its
original prose, index-aligned with `Findings`.

### Ripple Coherence Engine

The strategy graph is interconnected — changing one artifact can misalign others.
The Ripple Coherence Engine detects these misalignments, classifies them by
authority tier, and runs a convergence loop to reach equilibrium.

**After every `commit_batch`:**
1. Post-commit ripple analysis detects structural misalignments
2. Semantic change classification (via Memory when available) assigns authority tiers
3. Convergence loop iterates until equilibrium or damping limits
4. If equilibrium is reached with changes, an auto-published version snapshot is created

**Authority tiers:**
- `autonomous` — trivial/minor changes (high semantic similarity). The resolver
  drafts a fix and **stages** it (as of `fix-ripple-autonomous-autocommit`) —
  it does not commit directly. Prior to that change this tier committed with
  no human review at all whenever a `SignalResolver` was configured; that was
  a live gap, not intended behavior — see the change's `proposal.md`.
- `gated` — significant changes. Require human `commit_batch` approval.
- `escalated` — major changes. Require human review with blast radius acknowledgment.

**Equilibrium:** Threshold-based coherence score (0.0-1.0, default 0.70). Accounts for
natural inter-track tension (Product-Commercial divergence of 0.25 is normal).

**Damping:** 4-layer safety net — max iterations (5), change budget (0.50),
anchor drift (0.10 for North Star/formula), emergency brake (signal count increasing).

**Key tools:**
| Tool | Purpose |
|------|---------|
| `propose_change` | Preview blast radius before committing |
| `coherence_check` | Full-graph coherence analysis |
| `list_signals` | View active ripple signals |
| `generate_ripple_batch` | Context for AI-assisted resolution |
| `acknowledge_signal` | Mark signal as seen |
| `resolve_signal` | Mark signal as addressed |
| `dismiss_signal` | Mark signal as intentional |
| `get_equilibrium_status` | Current coherence score and breakdown |
| `get_convergence_history` | Past convergence runs and outcomes |
| `get_ripple_config` | Current thresholds and baselines |
| `update_ripple_config` | Adjust thresholds and baselines |

**Configuration examples:**

Default config (conservative — suitable for most organizations):
```json
{
  "equilibrium_threshold": 0.70,
  "damping": {"max_iterations": 5, "change_budget": 0.50, "anchor_drift_limit": 0.10},
  "authority_thresholds": {
    "_default": {"autonomous_above": 0.85, "gated_above": 0.70},
    "north_star": {"autonomous_above": 0.92, "gated_above": 0.80},
    "feature": {"autonomous_above": 0.80, "gated_above": 0.65}
  },
  "natural_tension_baselines": {
    "commercial|product": 0.25, "product|strategy": 0.15,
    "commercial|org_ops": 0.25, "org_ops|strategy": 0.15
  }
}
```

Product-led growth (low Product-Commercial tension, tighter equilibrium):
```json
{
  "equilibrium_threshold": 0.80,
  "natural_tension_baselines": {
    "commercial|product": 0.10,
    "product|strategy": 0.10
  }
}
```

Enterprise sales (higher natural tension between Product and Commercial):
```json
{
  "equilibrium_threshold": 0.65,
  "natural_tension_baselines": {
    "commercial|product": 0.35,
    "commercial|strategy": 0.30
  }
}
```

**Dual-mode operation:**
- **Agent-orchestrated** (no LLM provider configured): The convergence loop
  detects and classifies signals only. The AI agent sees the
  `convergence_summary` in the `commit_batch` response and drives resolution
  via subsequent MCP calls.
- **Server-orchestrated** (an LLM provider is configured — this is not a
  future/Phase-4 mode, it is live today, gated only on `LLM_AUTH_MODE` being
  set, independent of web UI phase): the convergence loop drafts and **stages**
  fixes for low-authority signals for human review, rather than applying them
  directly.

### Automatic value model alignment

`AlignPortfolio` sets the `active` flags of value model components from the Key
Result targets in the roadmap, and auto-commits without review. It runs on its own
in two places: the heartbeat's consistency check (every tick, every instance) and
the AIM cycle's `align_portfolio` step. An instance turns both off with
`skip_align_portfolio: true` in its `aim_trigger_config`; calling the
`align-portfolio` skill still works. A run that changes something records a summary
and what it considered on the mutations it writes, and `health_check` reports it in
`value_model_alignment`.

### Strategy Versioning Workflow

1. Mutate artifacts via MCP tools (create/update features, north star, etc.)
2. `publish_version` — snapshots all artifacts + relationships as an atomic version
3. `list_versions` / `diff_versions` — review version history and changes
4. `restore_version` — revert to a previous version's state (creates a new version)

Versions are also auto-published when the convergence loop reaches equilibrium
with changes. Auto-published versions are tagged with `source='convergence'` and
include the equilibrium score and convergence summary in their metadata.

### GitHub Auth Model — READ THIS FIRST

**See `docs/GITHUB_AUTH_MODEL.md` for the full reference.** Summary:

Strategy-server uses **two separate GitHub auth mechanisms**:

| Mechanism | Env vars | Used for | App install required? |
|-----------|----------|----------|----------------------|
| GitHub App (JWT) | `GITHUB_APP_ID` + `GITHUB_APP_PRIVATE_KEY_PATH` | **All pushes**, AIM auto-push, every MCP sync tool | **Yes** — per org |
| User OAuth token | `GITHUB_OAUTH_CLIENT_ID` + `GITHUB_OAUTH_CLIENT_SECRET` | Connect flow, repo browsing, **web-UI import only** | **No** |

**The key insight — read direction and write direction differ:**

| Operation | Token path | Per-org App install? |
|-----------|-----------|----------------------|
| Connect + browse repos | user OAuth | No |
| Import — web UI | user OAuth (`ImportFromGithubWithUserToken`) | No |
| Import — MCP tool | App | Yes |
| **Push — anywhere, including the web UI** | **App only** | **Yes** |
| AIM auto-push | App | Yes |
| Sync state / history — MCP | App | Yes |

**Stored user tokens are encrypted** (`internal/seal`, AES-256-GCM, bound to the
user) with `EPF_DATA_ENCRYPTION_KEYS`; `domain/user/github_token.go` is the only
reader and writer of `users.github_access_token`, and `domain.User` has no field
for it. Production with OAuth configured refuses to start without a key.
Development without one stores tokens unencrypted and says so at start-up.

**There is no user-token push path.** `domain/sync.SyncToGithub` returns
`ErrBadRequest` when the App writer is nil, and the web UI's push button
(`internal/handler/handler_settings.go`) calls straight through to it. No
`PushToGithubWithUserToken` exists. So a connected user can browse and import
across every org they belong to with no admin involvement, but **cannot push
back to any org where the App is not installed** — see issues #55 and #56 for whether
that asymmetry is deliberate.

Practical consequence for multi-tenant use: the App must be installed on
**every org whose strategy repo you intend to write to**. That is intrinsic to
GitHub Apps (an installation *is* the grant, and tokens are minted per
installation), not a strategy-server choice.

**The OAuth side is a separate CLASSIC OAuth App, not the GitHub App's own
OAuth.** `GITHUB_OAUTH_CLIENT_ID` is an `Ov23…` classic client id and issues
`gho_` tokens. This is deliberate — see `docs/GITHUB_AUTH_MODEL.md` §2 for the
full reasoning.

Do not "fix" this to use the GitHub App's client id. `ghu_` tokens are scoped
to what the **App installation** can reach, so switching would shrink the
connect flow from "every repo you can access" to "repos in orgs where an admin
already installed the App" — breaking browsing on exactly the orgs that have
not onboarded yet. Verified live: the `gho_` token reads 4 of 5 linked strategy
repos with `push: true`, across four orgs with zero App installations.

The one real cost of `gho_`: it cannot call `GET /user/installations` (403 —
*"You must authenticate with an access token authorized to a GitHub App"*).
`domain/sync.ListUserInstallations` exists for that call and consequently has
**no production caller**; the connect flow uses `ScanUserRepos` instead. Treat
that function as dead until the token strategy changes.

**Private org repos additionally need the OAuth App approved** in the org's
third-party access policy, which is a *different* admin action from installing
the GitHub App. A repo can be pushable-but-invisible: `Assetfront-Software`
currently 404s for the user token while the other four orgs return 200.

### GitHub Sync Workflow (Strategy-as-Code)

Full bidirectional lifecycle. Three flows: **Genesis** (scaffold → push),
**Connect** (user connects GitHub → browse repos → import → edit → push),
**Ongoing** (import when remote changes, auto-push after AIM cycles).

**User connect flow (web UI — no App install needed for steps 1-4):**
1. User visits `/github/connect` → clicks "Connect GitHub account"
2. OAuth dance with `repo,read:user` scope → token stored in `users.github_access_token`
3. All repos user has access to shown (across all orgs) — no App install required
4. User picks repo → Import or Link → work in the UI
5. **Push back — requires the App installed on that repo's org.** This step does
   not use the user's token; it calls `SyncToGithub`, which is App-only.

**MCP tool flow (App installation required):**
- `update_instance(instance_id, github_repo="org/repo")` to link
- `import_from_github(instance_id, branch?)` — smart four-state import
- `sync_to_github(instance_id, version_id?, full?)` — branch + commit + PR with only the artifacts changed since the last import or merged sync (`full` writes all); never deletes files
- `get_sync_state(instance_id)`, `get_sync_status(instance_id)` — status checks
- `get_sync_info()` — registered on every server: says whether GitHub sync is `enabled`, `disabled` or `degraded` and why (recorded once at startup in `Services.GithubSync`), which tools are missing, and what to use instead. `health_check` (`github_sync`) and `get_instance` (`github_sync_available`, `github_sync_state`, `github_sync_reason`) report the same

**AIM auto-push (App installation required):**
Every AIM cycle snapshot triggers a GitHub PR automatically in the background.
Failures are logged but never block the cycle. Requires App installed on target org.

**Branch support:** EPF instances are documentation, not deployable code. In
mature products, the instance lives on `dev` and never merges to `main/prod`.

**App permissions needed:** `Contents: Read & write`, `Pull requests: Read & write`

### Schema Registry

The server maintains a runtime schema registry in PostgreSQL. On startup,
embedded schemas are auto-imported. Validation uses a 3-tier lookup:
1. DB exact match (version + dialect)
2. DB latest version (standard dialect)
3. Embedded fallback

After syncing schemas from canonical-epf, run the decomposer reconciliation
test to verify field compatibility:

```bash
go test ./internal/embedded/... -run TestDecomposerFieldsMatchSchemas
```

Use `get_agent_for_task(task_description)` as the entry point — it routes to the
right tool or agent based on keyword matching.
