// Package mcpserver wires all strategy-server domain services to MCP tools.
//
// Tool inventory: every registered tool, with its category and access level, is
// listed in self-model.json (`task selfmodel:generate` writes it and
// `task selfmodel:check` fails when it is stale).
//
// All write tools create staged mutations; commit_batch promotes them.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"gopkg.in/yaml.v3"

	accesstokendom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/accesstoken"
	activitydom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/activity"
	aimdom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/aim"
	appdom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/app"
	evidencedom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/evidence"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/heartbeat"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/instance"
	orgdom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/org"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/pack"
	rippledom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/ripple"
	schemadom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/schema"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/semantic"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/skillexec"
	skillrundom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/skillrun"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/strategy"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/strategyread"
	syncdom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/sync"
	userdom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/user"
	versiondom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/version"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/workspace"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/agent"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/embedded"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/langs"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/pipeline"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/verdict"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/pkg/apperror"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/pkg/orchestration"
)

// Services bundles all domain services used by the MCP server.
type Services struct {
	Workspace     *workspace.Service
	Instance      *instance.Service
	Strategy      *strategy.Service
	Pack          *pack.Service
	App           *appdom.Service
	Semantic      *semantic.Service
	Org           *orgdom.Service
	Schema        *schemadom.Service       // optional — nil falls back to embedded-only validation
	Version       *versiondom.Service      // optional — nil disables versioning tools
	Sync          *syncdom.Service         // optional — nil disables GitHub sync tools
	Ripple        *rippledom.Service       // optional — nil disables ripple coherence tools
	AIM           *aimdom.Service          // optional — nil disables AIM agent loop tools
	SkillExecutor *skillexec.Executor      // optional — nil = interactive-only for run_skill
	SkillRun      *skillrundom.Service     // optional — nil disables skill run observability tools
	Heartbeat     HeartbeatService         // optional — nil disables heartbeat MCP tools
	Resolver      rippledom.SignalResolver // optional — nil = agent-orchestrated mode
	Orchestration orchestration.EngineAPI  // optional — nil disables orchestrator MCP tools
	Evidence      *evidencedom.Service     // optional — nil disables evidence MCP tools
	Activity      *activitydom.Service     // optional — nil disables activity stream MCP tools
	Watchdog      WatchdogRunner           // optional — nil disables watchdog health checks in health_check
	AccessToken   *accesstokendom.Service  // optional — nil disables access-token management tools
	User          *userdom.Service         // optional — nil means no caller has a connected GitHub account

	// GithubSync is what the server found out about GitHub sync at startup. The
	// zero value means nothing was recorded: Sync != nil then reads as enabled
	// and Sync == nil as disabled.
	GithubSync syncdom.Availability

	// GithubAppInstallURL is the GitHub App installation URL, e.g.
	// "https://github.com/apps/emergent-strategy/installations/new".
	// Empty string when GITHUB_APP_SLUG is not configured.
	GithubAppInstallURL string
}

// WatchdogRunner runs a watchdog health check for an instance.
// The watchdog.Service satisfies this interface via its RunAny method.
type WatchdogRunner interface {
	RunAny(ctx context.Context, instanceID uuid.UUID) (any, error)
}

// HeartbeatService is the interface used by MCP heartbeat tools.
type HeartbeatService interface {
	ListSignals(ctx context.Context, instanceID uuid.UUID) ([]heartbeat.Signal, error)
	ListAllSignals(ctx context.Context, instanceID uuid.UUID) ([]heartbeat.Signal, error)
	Acknowledge(ctx context.Context, signalID uuid.UUID) error
	// Proposal management.
	ListProposals(ctx context.Context, instanceID uuid.UUID, status string) ([]heartbeat.Proposal, error)
	GetProposal(ctx context.Context, proposalID uuid.UUID) (*heartbeat.Proposal, error)
	ApproveProposal(ctx context.Context, proposalID uuid.UUID, starter heartbeat.CycleStarter, workflowName string) (*heartbeat.Proposal, error)
	DeferProposal(ctx context.Context, proposalID uuid.UUID, duration time.Duration) (*heartbeat.Proposal, error)
}

// New creates and registers all MCP tools, returning the StreamableHTTPServer
// that can be mounted at any path as an http.Handler.
//
// Tool filtering: by default only "core" tools (~13) are visible to clients.
// Clients call set_tool_filter to activate additional categories (e.g.
// "features", "aim", "ripple") which triggers a tools/list_changed notification.
// Call list_tool_categories to see all available categories and tool counts.
// NewMCPServer builds the *server.MCPServer with every tool registered
// against the given services, without wrapping it as an HTTP handler.
// Extracted from New so internal/selfmodel can introspect the real,
// live-registered tool set (via the returned server's ListTools) rather
// than maintaining a second, hand-copied list that could drift from this
// one — see NewMCPServerForIntrospection's doc comment for why that
// matters.
func NewMCPServer(svc Services) *server.MCPServer {
	filterState := newToolFilterState()

	// The tool-handler middleware and the unregister hook both need the server
	// they belong to, but both are construction-time options. s is captured by
	// reference and read only from callbacks that fire after construction.
	var s *server.MCPServer
	serverRef := func() *server.MCPServer { return s }

	hooks := &server.Hooks{}
	hooks.AddOnUnregisterSession(func(_ context.Context, session server.ClientSession) {
		filterState.forget(session.SessionID())
	})

	s = server.NewMCPServer(
		"strategy-server",
		"1.0.0",
		server.WithToolCapabilities(true),
		server.WithPromptCapabilities(true),
		server.WithInstructions(agent.ServerInstructions()),
		server.WithToolFilter(filterState.filterTools),
		// Order matters. mcp-go applies tool middlewares outermost-first, so
		// the write gate registered here runs before autoActivate: a refused
		// write must not also activate its category as a side effect, which
		// would let a read-only caller reshape its own tool list by probing
		// tools it may not call.
		server.WithToolHandlerMiddleware(writeGateMiddleware),
		server.WithToolHandlerMiddleware(filterState.autoActivate(serverRef)),
		server.WithHooks(hooks),
	)

	registerToolFilterTools(s, filterState, serverRef)
	registerWorkspaceReadTools(s, svc)
	registerInstanceReadTools(s, svc)
	registerArtifactContextTools(s, svc)
	registerBoundedReadTools(s, svc)
	registerArtifactMutationTools(s, svc)
	registerWorkPackageTools(s, svc)
	registerSemanticReadTools(s, svc)
	registerEmbeddedKnowledgeTools(s)
	registerAgentRuntimeTools(s, svc)
	registerWorkspaceWriteTools(s, svc)
	registerMutationWriteTools(s, svc)
	registerExpandedWriteTools(s, svc)
	registerBatchWriteTools(s, svc)
	registerDerivedReadTools(s, svc)
	registerValidationTools(s, svc)
	registerValueModelLinkTools(s, svc)
	registerExportTools(s, svc)
	registerAIMTools(s, svc)
	registerPackTools(s, svc)
	registerOrgTools(s, svc)
	registerTokenTools(s, svc)
	registerPhase2cTools(s, svc)
	registerVersionTools(s, svc)
	registerSyncTools(s, svc)
	registerRippleTools(s, svc)
	registerAIMAgentTools(s, svc)
	registerAIMOrchestratorTools(s, svc)
	registerHeartbeatTools(s, svc)
	registerEvidenceTools(s, svc)
	registerActivityTools(s, svc)
	registerSkillRunTools(s, svc)
	registerKnowledgePrompt(s)

	return s
}

func New(svc Services) http.Handler {
	return NewHTTPHandler(NewMCPServer(svc))
}

// NewHTTPHandler wraps an MCP server as the streamable HTTP handler mounted
// at /mcp. Every request's ?categories= parameter is read into its context,
// so the categories it names are visible from a session's first tools/list
// (see tool_filter_url.go).
func NewHTTPHandler(s *server.MCPServer) http.Handler {
	return server.NewStreamableHTTPServer(s,
		server.WithHTTPContextFunc(urlCategoriesContext),
	)
}

// registerToolFilterTools registers the meta-tools for category-based tool filtering.
func registerToolFilterTools(s *server.MCPServer, filterState *toolFilterState, serverRef func() *server.MCPServer) {
	// list_tool_categories — shows all categories with tool counts and active status
	s.AddTool(
		mcp.NewTool("list_tool_categories",
			mcp.WithDescription("USE FIRST to see which tool categories are available and active. Returns categories with tool counts. By default only 'core' tools are visible — use set_tool_filter to activate more."),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			sessionID := ""
			if session := server.ClientSessionFromContext(ctx); session != nil {
				sessionID = session.SessionID()
			}
			categories := filterState.buildCategoryList(ctx, sessionID)
			raw, err := json.Marshal(categories)
			if err != nil {
				// MCP convention: surface tool-level failures via the result, not
				// a Go error. A non-nil Go error is a protocol-level failure.
				return mcp.NewToolResultError(langs.T(ctx, "error.mcp_marshal_categories")), nil //nolint:nilerr
			}
			return mcp.NewToolResultText(string(raw)), nil
		},
	)

	// set_tool_filter — activates one or more tool categories for this session
	s.AddTool(
		mcp.NewTool("set_tool_filter",
			mcp.WithDescription("USE WHEN you need tools from a specific category. Activates tool categories so they appear in tools/list. Pass category names from list_tool_categories. The 'core' category is always active. Pass 'all' to show every tool."),
			mcp.WithArray("categories",
				mcp.Required(),
				mcp.Description("Category names to activate, e.g. [\"features\", \"aim\"]. Use [\"all\"] to show all tools."),
				mcp.WithStringItems(),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			session := server.ClientSessionFromContext(ctx)
			if session == nil {
				return mcp.NewToolResultText(langs.T(ctx, "mcp.tool_filter.no_session")), nil
			}

			categoryNames := req.GetStringSlice("categories", nil)

			// "all" expands to every category
			for _, name := range categoryNames {
				if name == "all" {
					categoryNames = append(categoryNames[:0], CategoryOrder...)
					break
				}
			}

			filterState.setCategories(session.SessionID(), categoryNames)

			// The tool list this client sees just changed. Announce it —
			// the package doc and this tool's contract have always promised
			// a tools/list_changed notification here, and until now none was
			// ever sent, leaving clients to guess that they should re-poll.
			filterState.announceToolListChanged(ctx, serverRef)

			// Count from the resulting active set rather than from the
			// request. The previous arithmetic added core on top of
			// categoryNames unconditionally, so "all" (which already
			// contains core) reported 15 categories and ~166 tools when the
			// real answer is 14 and 153 — a number an agent may well act on.
			active := filterState.activeFor(ctx, session.SessionID())
			toolCount := 0
			for _, cat := range ToolCategories {
				if active[cat] {
					toolCount++
				}
			}

			return mcp.NewToolResultText(fmt.Sprintf(
				langs.T(ctx, "mcp.tool_filter.updated"),
				len(active),
				toolCount,
			)), nil
		},
	)
}

// registerKnowledgePrompt registers the strategy-server domain knowledge base
// as an MCP Prompt. Clients call get_prompt("strategy-server") at session start
// to orient themselves before using any other tools.
func registerKnowledgePrompt(s *server.MCPServer) {
	s.AddPrompt(
		mcp.NewPrompt(
			"strategy-server",
			mcp.WithPromptDescription("Domain orientation for strategy-server: data model, tool-use patterns, workflow guidance, and common mistakes to avoid. Call this at session start before using other tools."),
		),
		func(_ context.Context, _ mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			return &mcp.GetPromptResult{
				Description: "strategy-server domain knowledge base",
				Messages: []mcp.PromptMessage{
					{
						Role:    mcp.RoleUser,
						Content: mcp.NewTextContent(agent.Format()),
					},
				},
			}, nil
		},
	)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func toolErr(ctx context.Context, err error) *mcp.CallToolResult {
	return mcp.NewToolResultError(apperror.LocalizeErr(ctx, err))
}

func argString(req mcp.CallToolRequest, key string) string {
	return req.GetString(key, "")
}

func argInt(req mcp.CallToolRequest, key string, def int) int {
	return req.GetInt(key, def)
}

func parseUUID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, apperror.ErrBadRequest.WithDetail(fmt.Sprintf("invalid UUID %q: %v", s, err))
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// Read tools — workspace + instance
// ---------------------------------------------------------------------------

func registerWorkspaceReadTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("list_workspaces",
		mcp.WithDescription("USE WHEN you need to enumerate all accessible workspaces."),
		mcp.WithString("cursor", mcp.Description("Pagination cursor from previous response")),
		mcp.WithString("limit", mcp.Description("Max results per page (1–200)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		result, err := svc.Workspace.ListWorkspaces(ctx, workspace.ListParams{
			Cursor: argString(req, "cursor"),
			Limit:  argInt(req, "limit", 50),
			OrgIDs: userOrgIDs(ctx, svc),
		})
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(result)
	})

	s.AddTool(mcp.NewTool("get_workspace",
		mcp.WithDescription("USE WHEN you need details for a specific workspace by ID."),
		mcp.WithString("workspace_id", mcp.Required(), mcp.Description("Workspace UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "workspace_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertWorkspaceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		ws, err := svc.Workspace.GetWorkspace(ctx, id)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(ws)
	})
}

func registerInstanceReadTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("list_instances",
		mcp.WithDescription("USE WHEN you need to list strategy instances in a workspace."),
		mcp.WithString("workspace_id", mcp.Required(), mcp.Description("Workspace UUID")),
		mcp.WithString("cursor", mcp.Description("Pagination cursor")),
		mcp.WithString("limit", mcp.Description("Max results")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		wsID, err := parseUUID(argString(req, "workspace_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertWorkspaceAccess(ctx, svc, wsID); err != nil {
			return toolErr(ctx, err), nil
		}
		result, err := svc.Instance.ListInstances(ctx, instance.ListParams{
			WorkspaceID: wsID,
			Cursor:      argString(req, "cursor"),
			Limit:       argInt(req, "limit", 50),
		})
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(result)
	})

	s.AddTool(mcp.NewTool("get_instance",
		mcp.WithDescription("USE WHEN you need details and health status for a specific instance. Includes github_sync_available, github_sync_state and, when sync is not enabled, github_sync_reason."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		inst, err := svc.Instance.GetInstance(ctx, id)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(withGithubSync(inst, svc))
	})

	registerFindInstanceByRepoTool(s, svc)

	registerHealthCheckTool(s, svc)
}

// alignmentHealth reports the state of automatic value model alignment.
func alignmentHealth(ctx context.Context, svc Services, id uuid.UUID) map[string]any {
	automatic := svc.Strategy.AlignmentAutomatic(ctx, id)
	block := map[string]any{"automatic": automatic}
	if automatic {
		block["note"] = "The heartbeat and the AIM cycle switch on the value model components that Key Results target, and the layers above them, without review. They never switch anything off. Set skip_align_portfolio: true in the instance's aim_trigger_config to stop that; the align-portfolio skill still runs when called."
	} else {
		block["note"] = "Automatic alignment is off for this instance (skip_align_portfolio in its aim_trigger_config). The align-portfolio skill still runs when called."
	}
	rec, err := svc.Strategy.LastAlignment(ctx, id)
	if err != nil || rec == nil {
		return block
	}
	block["last_changed_at"] = rec.AppliedAt
	block["summary"] = rec.Summary
	block["tracks_changed"] = rec.TracksChanged
	block["total_activated"] = rec.TotalActivated
	block["total_deactivated"] = rec.TotalDeactivated
	block["krs_found"] = rec.KRsFound
	block["krs_with_targets"] = rec.KRsWithTargets
	block["krs_by_group"] = rec.KRsByGroup
	return block
}

// registerHealthCheckTool registers health_check. Split out of
// registerInstanceReadTools to keep that function under the gocognit
// threshold: health_check aggregates pack, schema, ripple, equilibrium and
// watchdog status, each behind its own nil-service guard.
func registerHealthCheckTool(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("health_check",
		mcp.WithDescription("USE WHEN you need a health report and artifact completeness summary for an instance. content_integrity says how many of the artifacts are unmodified framework content (canonical definitions, templates, packaged value models) rather than the company's own. value_model_alignment says whether value model active flags are re-aligned to Key Result targets automatically, and when and what that last changed. github_sync says whether GitHub sync is enabled, disabled or degraded on this server, and why."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		inst, err := svc.Instance.GetInstance(ctx, id)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		artifacts, err := svc.Strategy.ListCurrentArtifacts(ctx, id, "")
		if err != nil {
			return toolErr(ctx, err), nil
		}

		// Standard pack status: report current version and whether it is up to date.
		serverVersion := strings.TrimSpace(embedded.Version)
		standardPackStatus := map[string]any{
			"server_version": serverVersion,
			"installed":      false,
		}
		if svc.Pack != nil {
			packs, packErr := svc.Pack.ListInstalledPacks(ctx, id)
			if packErr == nil {
				for _, p := range packs {
					if p.PackName == pack.StandardPackName {
						standardPackStatus["installed"] = true
						standardPackStatus["installed_version"] = p.PackVersion
						standardPackStatus["up_to_date"] = p.PackVersion == serverVersion
						break
					}
				}
			}
		}

		// Schema registry status.
		schemaStatus := map[string]any{
			"schema_version": inst.SchemaVersion,
			"dialect":        inst.Dialect,
		}
		if svc.Schema != nil {
			schemaStatus["registry_available"] = true
			if latest, ok, schErr := svc.Schema.LatestVersion(ctx); schErr == nil && ok {
				schemaStatus["registry_latest_version"] = latest
			}
		} else {
			schemaStatus["registry_available"] = false
		}

		// Lifecycle mode detection — tells the user what to do next.
		lifecycle := detectLifecycleMode(ctx, svc, inst, artifacts)

		result := map[string]any{
			"instance":             inst,
			"artifact_count":       len(artifacts),
			"status":               inst.Status,
			"lifecycle":            lifecycle,
			"standard_pack_status": standardPackStatus,
			"schema_status":        schemaStatus,
		}

		// How much of artifact_count is unmodified framework content rather than
		// the company's own. Counts only: this block has no verdict.
		if integ, integErr := svc.Strategy.ReportIntegrity(ctx, id); integErr == nil {
			result["content_integrity"] = map[string]any{
				"counts":  integ.Counts,
				"scanned": integ.Scanned,
				"source":  integ.Source,
			}
		}

		// Automatic alignment of value model flags to Key Result targets: whether it
		// is on, and when and what it last changed. It runs on the heartbeat and in
		// the AIM cycle, and writes without review.
		result["value_model_alignment"] = alignmentHealth(ctx, svc, id)

		// Whether GitHub sync works on this server, and why not when it does not.
		result["github_sync"] = githubSyncHealth(svc)

		// Add ripple signal summary when available.
		if svc.Ripple != nil {
			counts, countErr := svc.Ripple.CountByStatus(ctx, id)
			if countErr == nil {
				activeTotal := counts["critical"] + counts["warning"] + counts["info"]
				signalSummary := map[string]any{
					"active_total":   activeTotal,
					"critical_count": counts["critical"],
					"warning_count":  counts["warning"],
					"info_count":     counts["info"],
				}
				if activeTotal > 0 {
					topSignals, _ := svc.Ripple.TopCritical(ctx, id, 3)
					signalSummary["top_signals"] = topSignals
				}
				result["ripple_signals"] = signalSummary
			}

			// Add equilibrium status.
			cfg, cfgErr := svc.Ripple.GetConfig(ctx, id)
			if cfgErr == nil {
				eqReport, eqErr := rippledom.ComputeEquilibrium(ctx, svc.Strategy.DB(), id, cfg)
				if eqErr == nil {
					result["equilibrium"] = map[string]any{
						"score":          eqReport.Score,
						"threshold":      eqReport.Threshold,
						"in_equilibrium": eqReport.InEquilibrium,
						"deficit":        eqReport.Deficit,
					}
				}
			}
		}

		// Add watchdog health report when available.
		if svc.Watchdog != nil {
			wdReport, wdErr := svc.Watchdog.RunAny(ctx, id)
			if wdErr == nil {
				result["watchdog"] = wdReport
			}
		}

		return mustJSON(result)
	})
}

// ---------------------------------------------------------------------------
// Read tools — strategy artifacts (context views)
// ---------------------------------------------------------------------------

// registerFindInstanceByRepoTool exposes repo → instance lookup.
//
// It is a core tool, alongside list_instances/get_instance, because it is the
// entry point for a client that knows only which repository it is running in.
// Requiring a workspace_id first — which meant list_workspaces, match on
// github_owner, list_instances, then filter client-side — made every consumer
// reimplement the same four-step lookup, and opencode-harness asked for this
// rather than build a fifth copy of it.
func registerFindInstanceByRepoTool(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("find_instance_by_repo",
		mcp.WithDescription("USE WHEN you know a GitHub repository and need the strategy instance(s) it uses. Searches both the instance's home repo and registered consumer repos. Returns a list — a repo can legitimately map to more than one instance."),
		mcp.WithString("github_repo", mcp.Required(), mcp.Description("Repository slug, e.g. emergent-company/opencode-harness")),
		mcp.WithString("base_path", mcp.Description("Optional path within the repo where the instance is mounted, e.g. docs/EPF/_instances/emergent. Omit to match any mount point.")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		repo := argString(req, "github_repo")
		basePath := argString(req, "base_path")

		matches, err := svc.Instance.FindByRepo(ctx, repo, basePath)
		if err != nil {
			return toolErr(ctx, err), nil
		}

		// This lookup is not workspace-scoped, so access has to be applied
		// per result rather than once up front. Inaccessible instances are
		// dropped silently — reporting them would leak their existence.
		visible := make([]instance.RepoMatch, 0, len(matches))
		for _, m := range matches {
			if err := assertInstanceAccess(ctx, svc, m.Instance.ID); err != nil {
				continue
			}
			visible = append(visible, m)
		}

		return mustJSON(map[string]any{
			"github_repo": repo,
			"base_path":   basePath,
			"matches":     visible,
			"count":       len(visible),
		})
	})
}

func registerArtifactContextTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("get_strategy_context",
		mcp.WithDescription("USE WHEN you need to know what strategy an instance defines. Returns an outline by default: which strategy documents exist, their sections and sizes, and what is not defined. It does not return the documents; read a section with get_section, or answer a cross-document question with get_view. Unmodified framework templates and definitions are counted, never returned as the company's strategy. Pass full=true for the authored documents' payloads, up to a 40000-character cap; anything left out is listed."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("full", mcp.Description(`Set to "true" to include authored payloads, bounded by max_chars (default and cap 40000).`)),
		mcp.WithString("max_chars", mcp.Description("Payload budget in characters when full=true (cap 40000)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		if argString(req, "full") != "true" {
			out, err := svc.Strategy.ReadOutline(ctx, id, "")
			if err != nil {
				return toolErr(ctx, err), nil
			}
			return mustJSON(out)
		}
		page, err := svc.Strategy.ListArtifactPage(ctx, id, strategy.ListOptions{
			WithPayload: true, MaxPayloadChars: argInt(req, "max_chars", 0), Limit: 200,
		})
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(page)
	})

	s.AddTool(mcp.NewTool("get_product_vision",
		mcp.WithDescription("USE WHEN you need the north star vision for a strategy instance. Returns the north star within a size budget; when it is larger, returns its sections with sizes instead (read one with get_section). Reports when the north star is not defined, for example an unmodified template. Pass full=true to raise the budget to the 40000-character cap."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("full", mcp.Description(`Set to "true" to use the full 40000-character cap instead of the default 12000.`)),
		mcp.WithString("max_chars", mcp.Description("Response budget in characters (default 12000, cap 40000)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		budget := argInt(req, "max_chars", 0)
		if argString(req, "full") == "true" {
			budget = strategyread.HardMaxChars
		}
		out, err := svc.Strategy.ReadSection(ctx, id, "north_star", "", budget)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(out)
	})

	s.AddTool(mcp.NewTool("get_personas",
		mcp.WithDescription("USE WHEN you need the target personas and their problems for a strategy instance. Reads the target users of the insight analyses, within a size budget; reports when none are defined. Same as get_view with view=personas."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("max_chars", mcp.Description("Response budget in characters (default 12000, cap 40000)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		return readViewTool(ctx, svc, id, req, "personas")
	})

	s.AddTool(mcp.NewTool("get_competitive_position",
		mcp.WithDescription("USE WHEN you need the competitive analysis for a strategy instance: the competitive landscape from the insight analyses, our positioning against each named competitor from the strategy formula, and the positioning statement, within a size budget. For one competitor use get_view with view=competitor. For other insight sections use get_section."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("max_chars", mcp.Description("Shared response budget in characters (default 12000, cap 40000)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		return readViewTool(ctx, svc, id, req, "competitive_position")
	})

	s.AddTool(mcp.NewTool("get_roadmap",
		mcp.WithDescription("USE WHEN you need the roadmap recipe for a strategy instance. Returns the roadmap within a size budget; when it is larger, returns its sections with sizes instead. Read one track with get_section (path tracks.<track>), or the objectives and key results with get_view view=objectives. Pass full=true to raise the budget to the 40000-character cap."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("full", mcp.Description(`Set to "true" to use the full 40000-character cap instead of the default 12000.`)),
		mcp.WithString("max_chars", mcp.Description("Response budget in characters (default 12000, cap 40000)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		budget := argInt(req, "max_chars", 0)
		if argString(req, "full") == "true" {
			budget = strategyread.HardMaxChars
		}
		out, err := svc.Strategy.ReadSection(ctx, id, "roadmap_recipe", "", budget)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(out)
	})

}

// readViewTool serves a tool that is a named view with only a budget argument.
// The caller has already checked access to the instance.
func readViewTool(ctx context.Context, svc Services, id uuid.UUID, req mcp.CallToolRequest, view string) (*mcp.CallToolResult, error) {
	out, err := svc.Strategy.ReadView(ctx, id, view, nil, argInt(req, "max_chars", 0))
	if err != nil {
		return toolErr(ctx, err), nil
	}
	return mustJSON(out)
}

// registerArtifactMutationTools registers feature and mutation read tools.
func registerArtifactMutationTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("list_features",
		mcp.WithDescription("USE WHEN you need the feature list with strategic alignment for an instance."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("include_archived", mcp.Description(`Set to "true" to include archived features in the response (default: false).`)),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		includeArchived := argString(req, "include_archived") == "true"
		features, err := svc.Strategy.ListArtifactsFiltered(ctx, id, "feature", includeArchived)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(features)
	})

	s.AddTool(mcp.NewTool("get_feature",
		mcp.WithDescription("USE WHEN you need full details and value model for a single feature."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("feature_key", mcp.Required(), mcp.Description("Feature artifact key, e.g. fd-001")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		raw, err := svc.Strategy.GetCurrentArtifact(ctx, id, argString(req, "feature_key"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(string(raw)), nil
	})

	s.AddTool(mcp.NewTool("list_artifacts",
		mcp.WithDescription("USE WHEN you need to list an instance's strategy artifacts with their index fields (type, key, name, track, status, size). Returns a page of index rows without payloads; read content with get_section. Unmodified framework content (canonical definitions, templates, packaged value models) is excluded and counted in framework_excluded; pass include_framework=true to list it with its integrity class. Pass full=true to include payloads up to a 40000-character cap; any omitted are marked."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_type", mcp.Description("Filter by artifact type, e.g. feature, value_model, roadmap_recipe")),
		mcp.WithString("include_framework", mcp.Description(`Set to "true" to include unmodified framework content.`)),
		mcp.WithString("full", mcp.Description(`Set to "true" to include payloads, bounded by max_chars.`)),
		mcp.WithString("max_chars", mcp.Description("Payload budget in characters when full=true (cap 40000)")),
		mcp.WithString("limit", mcp.Description("Page size (1-200, default 50)")),
		mcp.WithString("cursor", mcp.Description("Pagination cursor (next_cursor from a previous response)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		page, err := svc.Strategy.ListArtifactPage(ctx, id, strategy.ListOptions{
			ArtifactType:     argString(req, "artifact_type"),
			IncludeFramework: argString(req, "include_framework") == "true",
			WithPayload:      argString(req, "full") == "true",
			MaxPayloadChars:  argInt(req, "max_chars", 0),
			Limit:            argInt(req, "limit", 0),
			Cursor:           argString(req, "cursor"),
		})
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(page)
	})

	s.AddTool(mcp.NewTool("list_relationships",
		mcp.WithDescription("USE WHEN you need all cross-artifact relationships (contributes_to, depends_on, tests_assumption, etc.) for a specific artifact key."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_key", mcp.Required(), mcp.Description("Artifact key to query relationships for, e.g. fd-001 or FIRE/definitions/commercial/financing/cd-010-investor-pitch-decks")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		rels, err := svc.Strategy.ListRelationships(ctx, id, argString(req, "artifact_key"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(rels)
	})

	s.AddTool(mcp.NewTool("list_mutations",
		mcp.WithDescription("USE WHEN you need the change history for a strategy instance. Returns a page of changes, newest first, as a summary: what changed, when, by whom, and size_chars of the payload, without the payload itself. Pass full=true to include payloads, up to the 40000-character cap; read one change in full with get_mutation. A page cut at the budget says truncated and gives next_cursor to continue."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_type", mcp.Description("Filter by artifact type, e.g. feature")),
		mcp.WithString("include_staged", mcp.Description("true to include staged (uncommitted) mutations")),
		mcp.WithString("limit", mcp.Description("Max results per page (1–200, default 50)")),
		mcp.WithString("cursor", mcp.Description("Pagination cursor (mutation ID) from a previous response")),
		mcp.WithString("since_mutation_id", mcp.Description("Only mutations newer than this mutation, for polling")),
		mcp.WithString("full", mcp.Description(`Set to "true" to include payloads, up to the 40000-character cap.`)),
		mcp.WithString("max_chars", mcp.Description("Response budget in characters (default 12000, cap 40000)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		page, err := svc.Strategy.ListMutationPage(ctx, id, strategy.MutationListOptions{
			ArtifactType:    argString(req, "artifact_type"),
			IncludeStaged:   argString(req, "include_staged") == "true",
			Cursor:          argString(req, "cursor"),
			SinceMutationID: argString(req, "since_mutation_id"),
			Limit:           req.GetInt("limit", 50),
			WithPayload:     argString(req, "full") == "true",
			MaxChars:        requestBudget(req),
		})
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(page)
	})

	s.AddTool(mcp.NewTool("get_mutation",
		mcp.WithDescription("USE WHEN you need details for a specific mutation record by ID."),
		mcp.WithString("mutation_id", mcp.Required(), mcp.Description("Mutation UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "mutation_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		m, err := svc.Strategy.GetMutation(ctx, id)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(m)
	})
}

// ---------------------------------------------------------------------------
// Read tools — semantic
// ---------------------------------------------------------------------------

func registerSemanticReadTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("search_strategy",
		mcp.WithDescription("USE WHEN you need to discover where something is mentioned in an instance's own strategy. Search is discovery, not the answer: each hit is a short snippet, not authoritative text. A hit with artifact and path names the stored section it came from; confirm it with get_section (read_with gives the call) before answering, and cite that. Framework templates and definitions are excluded. Hits say how they were found in match: keyword (the words you typed, matched in the instance's own text, no synonyms) or semantic (Memory, by meaning). By default most of the hits are keyword hits, followed by a few semantic ones; without Memory, or when the instance's graph is not built, all are keyword hits. A keyword hit lists matched_terms and missing_terms: a hit with missing terms does not contain every word you asked for, so a hit missing the distinctive word is not an answer about it. An empty result does not mean the strategy is silent; check get_outline."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("query", mcp.Required(), mcp.Description("Natural language search query")),
		mcp.WithString("limit", mcp.Description("Max results (default 10, at most 25 for keyword search)")),
		mcp.WithString("mode", mcp.Description("auto (default): mostly keyword hits (the words in the instance's authored text) plus a share of semantic hits (Memory); keyword hits alone when Memory is unavailable or has no graph for the instance. semantic: Memory only. keyword: match the words in the instance's authored text only.")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		mode := argString(req, "mode")
		switch mode {
		case "":
			mode = searchModeAuto
		case searchModeAuto, searchModeSemantic, searchModeKeyword:
		default:
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail(
				fmt.Sprintf("mode %q is not one of auto, semantic, keyword", mode))), nil
		}
		hits, err := searchStrategy(ctx, svc, instID, argString(req, "query"), argInt(req, "limit", 10), mode)
		if errors.Is(err, semantic.ErrGraphNotReady) {
			return graphNotReady(err)
		}
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(hits)
	})

	s.AddTool(mcp.NewTool("detect_contradictions",
		mcp.WithDescription("USE WHEN you need to scan for structural contradictions in the strategy graph."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		results, err := svc.Semantic.DetectContradictions(ctx, instID.String())
		if errors.Is(err, semantic.ErrGraphNotReady) {
			return graphNotReady(err)
		}
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(results)
	})

	s.AddTool(mcp.NewTool("get_neighbors",
		mcp.WithDescription("USE WHEN you need the semantic graph neighbourhood of a strategy node — connected artifacts and edge types."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("node_key", mcp.Required(), mcp.Description("Artifact key to expand (e.g. fd-001)")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		results, err := svc.Semantic.GetNeighbors(ctx,
			instID.String(),
			argString(req, "node_key"),
		)
		if errors.Is(err, semantic.ErrGraphNotReady) {
			return graphNotReady(err)
		}
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(results)
	})

	s.AddTool(mcp.NewTool("run_scenario",
		mcp.WithDescription("USE WHEN you need to explore a what-if strategy branch without committing to main. Returns a scenario_id for evaluation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("description", mcp.Required(), mcp.Description("What-if question or hypothesis")),
		mcp.WithString("anchor_node", mcp.Description("Optional artifact key to anchor the scenario")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		scenarioID, err := svc.Semantic.RunScenario(ctx,
			instID.String(),
			argString(req, "description"),
			argString(req, "anchor_node"),
		)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]string{"scenario_id": scenarioID})
	})

	s.AddTool(mcp.NewTool("evaluate_scenario",
		mcp.WithDescription("USE WHEN you need to assess the impact of a what-if scenario on the strategy graph."),
		mcp.WithString("scenario_id", mcp.Required(), mcp.Description("Scenario ID from run_scenario")),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		result, err := svc.Semantic.EvaluateScenario(ctx,
			argString(req, "scenario_id"),
			instID.String(),
		)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(result)
	})

	s.AddTool(mcp.NewTool("commit_scenario",
		mcp.WithDescription("USE WHEN you want to promote a what-if scenario's mutations into a staging batch for review and commit."),
		mcp.WithString("scenario_id", mcp.Required(), mcp.Description("Scenario ID from run_scenario")),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		batchID, err := svc.Semantic.CommitScenario(ctx,
			argString(req, "scenario_id"),
			instID.String(),
		)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]string{"batch_id": batchID})
	})
}

// ---------------------------------------------------------------------------
// Write tools — workspace + instance lifecycle
// ---------------------------------------------------------------------------

func registerWorkspaceWriteTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("create_workspace",
		mcp.WithDescription("USE WHEN you need to register a new workspace for a GitHub organisation. Every workspace must belong to an org."),
		mcp.WithString("github_owner", mcp.Required(), mcp.Description("GitHub organisation or user login")),
		mcp.WithString("org_id", mcp.Required(), mcp.Description("Organisation UUID that will own this workspace")),
		mcp.WithString("display_name", mcp.Description("Human-readable workspace name")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		owner := argString(req, "github_owner")
		if owner == "" {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("github_owner is required")), nil
		}
		orgID, err := parseUUID(argString(req, "org_id"))
		if err != nil {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("org_id is required")), nil //nolint:nilerr
		}
		var namePtr *string
		if name := argString(req, "display_name"); name != "" {
			namePtr = &name
		}
		ws, err := svc.Workspace.CreateWorkspace(ctx, owner, namePtr, orgID)
		if err != nil {
			return toolErr(ctx, err), nil
		}

		return mustJSON(ws)
	})

	s.AddTool(mcp.NewTool("import_instance",
		mcp.WithDescription("USE WHEN you need to create an empty strategy instance in a workspace. Optionally link to a GitHub repo for future sync. Does not fetch artifacts. To bring artifacts in: the CLI `strategy-server import` always works; the MCP tool import_from_github exists only when the GitHub App is configured (get_sync_info says whether)."),
		mcp.WithString("workspace_id", mcp.Required(), mcp.Description("Workspace UUID")),
		mcp.WithString("name", mcp.Required(), mcp.Description("Instance display name")),
		mcp.WithString("github_repo", mcp.Description("GitHub repo slug, e.g. org/repo")),
		mcp.WithString("github_base_path", mcp.Description("Path prefix within the repo")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		wsID, err := parseUUID(argString(req, "workspace_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertWorkspaceAccess(ctx, svc, wsID); err != nil {
			return toolErr(ctx, err), nil
		}
		p := instance.ImportParams{
			WorkspaceID: wsID,
			Name:        argString(req, "name"),
		}
		if repo := argString(req, "github_repo"); repo != "" {
			p.GithubRepo = &repo
		}
		if path := argString(req, "github_base_path"); path != "" {
			p.GithubBasePath = &path
		}
		inst, err := svc.Instance.ImportInstance(ctx, p)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(inst)
	})

	// scaffold_instance — create a new instance pre-populated with READY-phase templates.
	s.AddTool(mcp.NewTool("scaffold_instance",
		mcp.WithDescription("USE WHEN you need to create a new strategy instance with template artifacts pre-populated. Creates the instance with all READY-phase artifacts (north star, foundations, formula, roadmap, insights) seeded from canonical templates, giving the user a starting point to fill in rather than a blank slate."),
		mcp.WithString("workspace_id", mcp.Required(), mcp.Description("Workspace UUID")),
		mcp.WithString("name", mcp.Required(), mcp.Description("Product or strategy name")),
		mcp.WithString("github_repo", mcp.Description("GitHub repo slug, e.g. org/repo")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		wsID, err := parseUUID(argString(req, "workspace_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertWorkspaceAccess(ctx, svc, wsID); err != nil {
			return toolErr(ctx, err), nil
		}

		// Load READY-phase templates and parse to JSON payloads.
		templateMap := map[string]string{
			"north_star":           "READY/00_north_star.yaml",
			"insight_analyses":     "READY/01_insight_analyses.yaml",
			"strategy_foundations": "READY/02_strategy_foundations.yaml",
			"insight_opportunity":  "READY/03_insight_opportunity.yaml",
			"strategy_formula":     "READY/04_strategy_formula.yaml",
			"roadmap_recipe":       "READY/05_roadmap_recipe.yaml",
		}

		initialPayloads := make(map[string]any)
		var seededArtifacts []string
		for key, templatePath := range templateMap {
			yamlBytes, tErr := embedded.GetTemplate(templatePath)
			if tErr != nil {
				continue // skip templates that don't exist
			}
			var parsed any
			if yErr := yaml.Unmarshal(yamlBytes, &parsed); yErr != nil {
				continue // skip unparseable templates
			}
			initialPayloads[key] = parsed
			seededArtifacts = append(seededArtifacts, key)
		}

		p := instance.ImportParams{
			WorkspaceID:     wsID,
			Name:            argString(req, "name"),
			InitialPayloads: initialPayloads,
		}
		if repo := argString(req, "github_repo"); repo != "" {
			p.GithubRepo = &repo
		}

		inst, err := svc.Instance.ImportInstance(ctx, p)
		if err != nil {
			return toolErr(ctx, err), nil
		}

		// ImportInstance stores mutations only. Derive strategy_artifacts so the
		// instance has current-state rows to read and to project into Memory.
		if _, err := svc.Strategy.BackfillIndex(ctx, inst.ID); err != nil {
			return toolErr(ctx, fmt.Errorf("scaffold: derive index: %w", err)), nil
		}

		return mustJSON(map[string]any{
			"instance":   inst,
			"scaffolded": true,
			"seeded":     seededArtifacts,
			"next_steps": []string{
				"1. Use get_product_vision to read the template North Star, then update_north_star to fill in your vision",
				"2. Use get_template to see any template structure before editing",
				"3. Use health_check to see current state and validate_instance for schema compliance",
				"4. Create features with create_feature — use get_schema('feature_definition_schema.json') for the required structure",
				"5. Use publish_version to snapshot your strategy when ready",
			},
		})
	})

	s.AddTool(mcp.NewTool("activate_instance",
		mcp.WithDescription("USE WHEN you need to set a strategy instance as the active one for its workspace."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		if err := svc.Instance.ActivateInstance(ctx, id); err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf(`{"activated":true,"instance_id":%q}`, id)), nil
	})

	s.AddTool(mcp.NewTool("archive_instance",
		mcp.WithDescription("USE WHEN you need to archive a strategy instance and discard its staged mutations."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		if err := svc.Instance.ArchiveInstance(ctx, id); err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf(`{"archived":true,"instance_id":%q}`, id)), nil
	})

	s.AddTool(mcp.NewTool("delete_instance",
		mcp.WithDescription("USE WHEN you need to delete a strategy instance. The instance disappears immediately and cannot be restored through the API; its semantic-graph (Memory) objects and scenario branches are removed asynchronously by the ingest service, usually within seconds. Rows in the database are soft-deleted, not erased. Use archive_instance instead if you only want to hide the instance."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		if err := svc.Instance.DeleteInstance(ctx, id); err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf(`{"deleted":true,"instance_id":%q}`, id)), nil
	})

	s.AddTool(mcp.NewTool("delete_workspace",
		mcp.WithDescription("USE WHEN you need to delete a workspace and all its strategy instances. Requires org_admin on the workspace's organisation; access tokens cannot do it. The workspace and its instances disappear immediately and cannot be restored through the API; their semantic-graph (Memory) objects and scenario branches are removed asynchronously. Rows in the database are soft-deleted, not erased."),
		mcp.WithString("workspace_id", mcp.Required(), mcp.Description("Workspace UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		wsID, err := parseUUID(argString(req, "workspace_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertWorkspaceAdmin(ctx, svc, wsID); err != nil {
			return toolErr(ctx, err), nil
		}
		if err := svc.Workspace.DeleteWorkspace(ctx, wsID); err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf(`{"deleted":true,"workspace_id":%q}`, wsID)), nil
	})
}

// ---------------------------------------------------------------------------
// Write tools — artifact mutations (staged writes)
// ---------------------------------------------------------------------------

func registerMutationWriteTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("update_north_star",
		mcp.WithDescription("USE WHEN you need to draft a north star vision change. Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded north star payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, "north_star", "north_star", "update")
	})

	s.AddTool(mcp.NewTool("create_feature",
		mcp.WithDescription("USE WHEN you need to draft a new feature definition. Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("feature_key", mcp.Required(), mcp.Description("Feature artifact key, e.g. fd-042")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded feature payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, argString(req, "feature_key"), "feature", "create")
	})

	s.AddTool(mcp.NewTool("update_feature",
		mcp.WithDescription("USE WHEN you need to draft an update to an existing feature. Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("feature_key", mcp.Required(), mcp.Description("Feature artifact key to update")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded updated feature payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, argString(req, "feature_key"), "feature", "update")
	})

	s.AddTool(mcp.NewTool("archive_feature",
		mcp.WithDescription("USE WHEN you need to draft archival of a feature. Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("feature_key", mcp.Required(), mcp.Description("Feature artifact key to archive")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, argString(req, "feature_key"), "feature", "archive")
	})
}

// ---------------------------------------------------------------------------
// Write tools — batch commit / discard
// ---------------------------------------------------------------------------

func registerBatchWriteTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("commit_batch",
		mcp.WithDescription("USE WHEN the user has confirmed a staged change and you need to commit the batch. Refuses a roadmap that lacks a track the schema requires (it would drop that track from every view); fix the roadmap, or set confirm_missing_tracks to commit it anyway."),
		mcp.WithString("batch_id", mcp.Required(), mcp.Description("Batch UUID returned by a write tool")),
		mcp.WithBoolean("confirm_missing_tracks", mcp.Description("Commit a roadmap even though it lacks required tracks. Only when the user has said the tracks are meant to go.")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return commitBatchHandler(ctx, svc, req)
	})

	s.AddTool(mcp.NewTool("discard_batch",
		mcp.WithDescription("USE WHEN the user has declined a staged change and you need to discard the batch."),
		mcp.WithString("batch_id", mcp.Required(), mcp.Description("Batch UUID returned by a write tool")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		batchID, err := parseUUID(argString(req, "batch_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}

		// Check access via batch → instance → workspace → org.
		instanceID := svc.Strategy.InstanceIDForBatch(ctx, batchID)
		if instanceID != uuid.Nil {
			if err := assertInstanceAccess(ctx, svc, instanceID); err != nil {
				return toolErr(ctx, err), nil
			}
		}

		n, err := svc.Strategy.DiscardBatch(ctx, batchID)
		if err != nil {
			return toolErr(ctx, err), nil
		}

		// Abort any AIM orchestration run awaiting human review for this batch.
		if svc.Orchestration != nil {
			if run, findErr := svc.Orchestration.FindRunByBatch(ctx, batchID.String()); findErr == nil && run != nil {
				if resumeErr := svc.Orchestration.Resume(ctx, run.ID, false); resumeErr != nil {
					slog.WarnContext(ctx, "discard_batch: orchestration abort failed (non-fatal)", "run_id", run.ID, "err", resumeErr)
				}
			}
		}

		return mustJSON(map[string]any{"discarded": true, "batch_id": batchID, "count": n})
	})
}

// commitBatchHandler commits a staged batch and runs the post-commit pipeline
// (orchestration resume, ripple analysis, schema-warning surfacing, evidence
// processing). Memory ingestion is triggered by the strategy service itself. Extracted from the commit_batch tool handler.
func commitBatchHandler(ctx context.Context, svc Services, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	batchID, err := parseUUID(argString(req, "batch_id"))
	if err != nil {
		return toolErr(ctx, err), nil
	}

	// Check access via batch → instance → workspace → org.
	instanceID := svc.Strategy.InstanceIDForBatch(ctx, batchID)
	if instanceID != uuid.Nil {
		if err := assertInstanceAccess(ctx, svc, instanceID); err != nil {
			return toolErr(ctx, err), nil
		}
	}

	commit := svc.Strategy.CommitBatch
	if argBool(req, "confirm_missing_tracks") {
		commit = svc.Strategy.CommitBatchAllowingMissingTracks
	}
	n, err := commit(ctx, batchID)
	if err != nil {
		return toolErr(ctx, err), nil
	}

	// Resume any AIM orchestration run awaiting human review for this batch.
	// This makes MCP commit_batch equivalent to the web UI commit path.
	if svc.Orchestration != nil {
		if run, findErr := svc.Orchestration.FindRunByBatch(ctx, batchID.String()); findErr == nil && run != nil {
			if resumeErr := svc.Orchestration.Resume(ctx, run.ID, true); resumeErr != nil {
				slog.WarnContext(ctx, "commit_batch: orchestration resume failed (non-fatal)", "run_id", run.ID, "err", resumeErr)
			}
		}
	}

	// Post-commit ripple analysis: detect misalignments and auto-resolve.
	// Run the shared post-commit pipeline: ripple analysis, convergence loop,
	// adapt-foundations enqueue, schema validation warnings.
	result := map[string]any{"committed": true, "batch_id": batchID, "count": n}
	if instanceID != uuid.Nil {
		p := pipeline.PostCommitPipeline{
			RippleSvc:   svc.Ripple,
			SemanticSvc: svc.Semantic,
			StrategySvc: svc.Strategy,
			VersionSvc:  svc.Version,
			SkillExec:   svc.SkillExecutor,
			SchemaSvc:   svc.Schema,
			Resolver:    svc.Resolver,
		}
		pResult := p.Run(ctx, instanceID, batchID)
		if pResult.NewSignals > 0 || pResult.ResolvedSignals > 0 {
			result["ripple_signals"] = map[string]any{
				"new_signals":      pResult.NewSignals,
				"resolved_signals": pResult.ResolvedSignals,
				"active_total":     pResult.ActiveTotal,
			}
		}
		// Return full ConvergenceSummary for backward compat with existing tests/clients.
		result["convergence_summary"] = pResult.ConvergenceSummary

		if warnings := commitBatchValidationWarnings(ctx, svc, instanceID, batchID); len(warnings) > 0 {
			result["validation_warnings"] = warnings
			result["validation_note"] = "These artifacts were committed but have schema validation issues. Use validate_with_plan for a prioritized fix list."
		}
	}

	// Post-commit: mark evidence as processed if this batch contained an assessment report.
	if svc.Evidence != nil && instanceID != uuid.Nil {
		evInstID, evKeys := svc.Strategy.AssessmentEvidenceKeys(ctx, batchID)
		if evInstID != uuid.Nil && len(evKeys) > 0 {
			if markErr := svc.Evidence.MarkProcessed(ctx, evInstID, evKeys, batchID.String()); markErr != nil {
				slog.WarnContext(ctx, "commit_batch: failed to mark evidence as processed",
					"batch_id", batchID, "evidence_keys", evKeys, "error", markErr)
			} else {
				result["evidence_marked_processed"] = len(evKeys)
			}
		}
	}

	return mustJSON(result)
}

// commitBatchValidationWarnings validates the artifacts committed in a batch and
// returns human-readable schema warnings (non-blocking).
func commitBatchValidationWarnings(ctx context.Context, svc Services, instanceID, batchID uuid.UUID) []string {
	mutations, _, _ := svc.Strategy.ListMutations(ctx, instanceID, "", false, 100, "", "")
	var warnings []string
	for _, m := range mutations {
		if m.BatchID == nil || *m.BatchID != batchID {
			continue
		}
		var source embedded.SchemaSource
		if svc.Schema != nil {
			source = schemadom.NewRegistrySchemaSource(ctx, svc.Schema, "", "standard")
		}
		vr := embedded.ValidateArtifactWithSource(m.ArtifactType, m.Payload, source)
		if !vr.Valid {
			for _, e := range vr.Errors {
				warnings = append(warnings, fmt.Sprintf("%s: %s", m.ArtifactKey, e))
			}
		}
	}
	return warnings
}

// ---------------------------------------------------------------------------
// Agent runtime tools (Phase B+) — pending batches + describe
// ---------------------------------------------------------------------------

func registerAgentRuntimeTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("list_pending_batches",
		mcp.WithDescription("USE WHEN you need to see all staged (uncommitted) batches waiting for human review in an instance."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, id); err != nil {
			return toolErr(ctx, err), nil
		}
		batches, err := svc.Strategy.ListPendingBatches(ctx, id)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(batches)
	})

	s.AddTool(mcp.NewTool("describe_batch",
		mcp.WithDescription("USE WHEN you need to attach your agent identity and a human-readable description to a staged batch before presenting it for review."),
		mcp.WithString("batch_id", mcp.Required(), mcp.Description("Batch UUID to annotate")),
		mcp.WithString("agent_id", mcp.Required(), mcp.Description("Identifier of the agent authoring this batch, e.g. pathfinder")),
		mcp.WithString("description", mcp.Required(), mcp.Description("Human-readable summary of what this batch changes")),
		mcp.WithString("root_cause_key", mcp.Description("Optional: artifact key that triggered this ripple batch")),
		mcp.WithString("ripple_chain", mcp.Description("Optional: JSON array of artifact keys showing the propagation chain")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		batchID, err := parseUUID(argString(req, "batch_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		agentID := argString(req, "agent_id")
		description := argString(req, "description")
		if agentID == "" || description == "" {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("agent_id and description are required")), nil
		}
		if err := svc.Strategy.DescribeBatch(ctx, batchID, agentID, description); err != nil {
			return toolErr(ctx, err), nil
		}

		result := map[string]any{
			"described":   true,
			"batch_id":    batchID,
			"agent_id":    agentID,
			"description": description,
		}

		// Store ripple batch metadata if provided.
		rootCauseKey := argString(req, "root_cause_key")
		rippleChain := argString(req, "ripple_chain")
		if rootCauseKey != "" || rippleChain != "" {
			metadata := map[string]any{}
			if rootCauseKey != "" {
				metadata["root_cause_key"] = rootCauseKey
			}
			if rippleChain != "" {
				metadata["ripple_chain"] = json.RawMessage(rippleChain)
			}
			metaJSON, _ := json.Marshal(metadata)
			if metaErr := svc.Strategy.SetBatchMetadata(ctx, batchID, metaJSON); metaErr != nil {
				slog.WarnContext(ctx, "describe_batch: failed to set ripple metadata", "error", metaErr)
			} else {
				result["ripple_metadata"] = metadata
			}
		}

		return mustJSON(result)
	})
}

// ---------------------------------------------------------------------------
// Expanded write tools (Phase D) — READY/FIRE artifact mutations
// ---------------------------------------------------------------------------

func registerExpandedWriteTools(s *server.MCPServer, svc Services) {
	// --- READY phase typed wrappers ---

	s.AddTool(mcp.NewTool("update_strategy_foundations",
		mcp.WithDescription("USE WHEN you need to draft an update to the strategy foundations artifact (personas, positioning, ICP). Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded strategy_foundations payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, "strategy_foundations", "strategy_foundations", "update")
	})

	s.AddTool(mcp.NewTool("update_insight_analyses",
		mcp.WithDescription("USE WHEN you need to draft an update to the insight analyses artifact (competitive landscape, market trends). Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded insight_analyses payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, "insight_analyses", "insight_analyses", "update")
	})

	s.AddTool(mcp.NewTool("update_strategy_formula",
		mcp.WithDescription("USE WHEN you need to draft an update to the strategy formula artifact (vision, bets, OKRs). Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded strategy_formula payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, "strategy_formula", "strategy_formula", "update")
	})

	s.AddTool(mcp.NewTool("update_roadmap",
		mcp.WithDescription("USE WHEN you need to draft an update to the roadmap recipe artifact (phased feature delivery plan). Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded roadmap_recipe payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return stageArtifact(ctx, req, svc, "roadmap_recipe", "roadmap_recipe", "update")
	})

	// --- FIRE typed wrappers ---

	s.AddTool(mcp.NewTool("update_value_model",
		mcp.WithDescription("USE WHEN you need to draft an update to a value model artifact for a specific track (product, commercial, org_ops). Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("track", mcp.Required(), mcp.Description("Value model track, e.g. product, commercial, org_ops")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON-encoded value model payload")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		track := argString(req, "track")
		if track == "" {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("track is required")), nil
		}
		artifactKey := "value_model_" + track + ".value_model"
		return stageArtifact(ctx, req, svc, artifactKey, "value_model", "update")
	})

	// --- Generic escape hatch ---

	s.AddTool(mcp.NewTool("stage_artifact",
		mcp.WithDescription("USE WHEN you need to stage any EPF artifact type that doesn't have a dedicated write tool (e.g. org_ops_def, commercial_def, strategy_def, insight_opportunity, mappings). Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_type", mcp.Required(), mcp.Description("EPF artifact type, e.g. commercial_def, org_ops_def, strategy_def, value_model")),
		mcp.WithString("artifact_key", mcp.Required(), mcp.Description("Artifact key, e.g. fd-042 or FIRE/definitions/commercial/financing/cd-010")),
		mcp.WithString("action", mcp.Required(), mcp.Description("Mutation action: create, update, or archive")),
		mcp.WithString("payload", mcp.Description("JSON-encoded artifact payload (required for create/update)")),
		mcp.WithString("batch_id", mcp.Description("Existing batch UUID to append to")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		action := argString(req, "action")
		switch action {
		case "create", "update", "archive":
		default:
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("action must be create, update, or archive")), nil
		}
		artifactType := argString(req, "artifact_type")
		artifactKey := argString(req, "artifact_key")
		if artifactType == "" || artifactKey == "" {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("artifact_type and artifact_key are required")), nil
		}
		return stageArtifact(ctx, req, svc, artifactKey, artifactType, action)
	})

	// --- Multi-artifact staging ---

	s.AddTool(mcp.NewTool("batch_create_artifacts",
		mcp.WithDescription("USE WHEN you need to stage multiple new artifacts in a single batch — e.g. creating several features or definition files at once. All mutations share one batch_id. Returns batch_id for confirmation."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifacts", mcp.Required(), mcp.Description(`JSON array of artifacts to stage. Each item: {"artifact_type":"feature","artifact_key":"fd-042","payload":{...}}`)),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}

		artifactsJSON := argString(req, "artifacts")
		if artifactsJSON == "" {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("artifacts is required")), nil
		}

		var items []struct {
			ArtifactType string          `json:"artifact_type"`
			ArtifactKey  string          `json:"artifact_key"`
			Payload      json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal([]byte(artifactsJSON), &items); err != nil {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("artifacts must be a JSON array: "+err.Error())), nil //nolint:nilerr
		}
		if len(items) == 0 {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("artifacts array must not be empty")), nil
		}

		var batchID *uuid.UUID
		stagedKeys := make([]string, 0, len(items))

		for _, item := range items {
			if item.ArtifactType == "" || item.ArtifactKey == "" {
				return toolErr(ctx, apperror.ErrBadRequest.WithDetail("each artifact must have artifact_type and artifact_key")), nil
			}
			payload := item.Payload
			if len(payload) == 0 {
				payload = json.RawMessage("{}")
			}

			p := strategy.StageParams{
				InstanceID:   instID,
				ArtifactType: item.ArtifactType,
				ArtifactKey:  item.ArtifactKey,
				Action:       "create",
				Payload:      payload,
				BatchID:      batchID,
			}
			newBatchID, err := svc.Strategy.Stage(ctx, p)
			if err != nil {
				return toolErr(ctx, err), nil
			}
			if batchID == nil {
				batchID = &newBatchID
			}
			stagedKeys = append(stagedKeys, item.ArtifactKey)
		}

		return mustJSON(map[string]any{
			"staged":        true,
			"batch_id":      batchID,
			"artifact_keys": stagedKeys,
			"count":         len(stagedKeys),
			"note":          "Present this batch_id to the user for review. Call commit_batch only after explicit confirmation.",
		})
	})
}

// ---------------------------------------------------------------------------
// Read tools — embedded EPF knowledge (schemas, templates, agents, skills, wizards)
// ---------------------------------------------------------------------------

func registerEmbeddedKnowledgeTools(s *server.MCPServer) {
	// --- Agent routing ---
	s.AddTool(mcp.NewTool("get_agent_for_task",
		mcp.WithDescription("USE FIRST to route any task to the right tool or agent. Returns direct_tool or agent recommendation."),
		mcp.WithString("task_description", mcp.Required(), mcp.Description("Natural-language description of what you want to do")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		desc := argString(req, "task_description")
		if desc == "" {
			return mcp.NewToolResultError(langs.T(ctx, "error.mcp_task_description_required")), nil
		}
		result := agent.RouteTask(desc)
		return mustJSON(result)
	})

	// --- Schemas ---
	s.AddTool(mcp.NewTool("list_schemas",
		mcp.WithDescription("USE WHEN you need to discover which EPF artifact schemas are available for validation or authoring guidance."),
	), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		names, err := embedded.ListSchemas()
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{"schemas": names, "version": embedded.Version})
	})

	s.AddTool(mcp.NewTool("get_schema",
		mcp.WithDescription("USE WHEN you need the full JSON Schema for a specific EPF artifact type to validate content or understand required fields."),
		mcp.WithString("filename", mcp.Required(), mcp.Description("Schema filename, e.g. feature_definition_schema.json")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		data, err := embedded.GetSchema(argString(req, "filename"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(string(data)), nil
	})

	// --- Templates ---
	s.AddTool(mcp.NewTool("list_templates",
		mcp.WithDescription("USE WHEN you need to see the EPF artifact templates that ship with the framework across READY, FIRE, and AIM phases. These are FRAMEWORK templates with sample content, not any company's strategy: to answer what a company's strategy says, use get_outline and get_section."),
	), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		paths, err := embedded.ListTemplates()
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{"templates": paths, "version": embedded.Version})
	})

	s.AddTool(mcp.NewTool("get_template",
		mcp.WithDescription("USE WHEN you need the YAML template for a specific EPF artifact to scaffold a new artifact or understand its structure. This is FRAMEWORK sample content, not the company's strategy: do not present it as an answer about the company. For what a company's strategy says, use get_outline and get_section."),
		mcp.WithString("path", mcp.Required(), mcp.Description("Template path relative to templates root, e.g. READY/00_north_star.yaml")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		data, err := embedded.GetTemplate(argString(req, "path"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(string(data)), nil
	})

	// --- Agents ---
	s.AddTool(mcp.NewTool("list_agents",
		mcp.WithDescription("USE WHEN you need to discover which EPF AI agents are available for orchestrating authoring workflows."),
	), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		names, err := embedded.ListAgents()
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{"agents": names, "version": embedded.Version})
	})

	s.AddTool(mcp.NewTool("get_agent",
		mcp.WithDescription("USE WHEN you need the full agent definition (metadata + prompt) for a specific EPF agent to activate it or understand its capabilities."),
		mcp.WithString("name", mcp.Required(), mcp.Description("Agent directory name, e.g. pathfinder")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name := argString(req, "name")
		agentYAML, err := embedded.GetAgentYAML(name)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		prompt, err := embedded.GetAgentPrompt(name)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		result := map[string]any{
			"name":       name,
			"agent_yaml": string(agentYAML),
		}
		if len(prompt) > 0 {
			result["prompt"] = string(prompt)
		}
		return mustJSON(result)
	})

	// --- Skills ---
	s.AddTool(mcp.NewTool("list_skills",
		mcp.WithDescription("USE WHEN you need to discover which EPF skills are available to guide a specific authoring task."),
	), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		names, err := embedded.ListSkills()
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{"skills": names, "version": embedded.Version})
	})

	s.AddTool(mcp.NewTool("get_skill",
		mcp.WithDescription("USE WHEN you need the full skill definition (metadata + prompt) for a specific EPF skill to execute a guided authoring workflow."),
		mcp.WithString("name", mcp.Required(), mcp.Description("Skill directory name, e.g. feature-definition")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		name := argString(req, "name")
		skillYAML, err := embedded.GetSkillYAML(name)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		prompt, err := embedded.GetSkillPrompt(name)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		result := map[string]any{
			"name":       name,
			"skill_yaml": string(skillYAML),
		}
		if len(prompt) > 0 {
			result["prompt"] = string(prompt)
		}
		return mustJSON(result)
	})

	// --- Wizards (legacy) ---
	s.AddTool(mcp.NewTool("list_wizards",
		mcp.WithDescription("USE WHEN you need to discover available legacy EPF wizard files for artifact authoring guidance."),
	), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		names, err := embedded.ListWizards()
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{"wizards": names, "version": embedded.Version})
	})

	s.AddTool(mcp.NewTool("get_wizard",
		mcp.WithDescription("USE WHEN you need the full wizard instructions for a specific EPF artifact type (legacy format)."),
		mcp.WithString("filename", mcp.Required(), mcp.Description("Wizard filename, e.g. feature_definition.wizard.md")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		data, err := embedded.GetWizard(argString(req, "filename"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(string(data)), nil
	})
}

// ---------------------------------------------------------------------------
// Phase G: AIM lifecycle tools
// ---------------------------------------------------------------------------

func registerAIMTools(s *server.MCPServer, svc Services) {
	// create_lra — stage a new Living Reality Assessment.
	s.AddTool(mcp.NewTool("create_lra",
		mcp.WithDescription("USE WHEN you need to create a new Living Reality Assessment (LRA) artifact for an instance — captures the current strategic context before a launch or AIM cycle. Stages a mutation; call commit_batch after review."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_key", mcp.Required(), mcp.Description("Unique LRA key, e.g. lra-2025-q1")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("LRA JSON payload conforming to living_reality_assessment_schema")),
		mcp.WithString("batch_id", mcp.Description("Optional batch UUID to group with other staged mutations")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		payloadStr := argString(req, "payload")
		if !json.Valid([]byte(payloadStr)) {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("payload must be valid JSON")), nil
		}
		var batchID *uuid.UUID
		if bStr := argString(req, "batch_id"); bStr != "" {
			bid, err := parseUUID(bStr)
			if err != nil {
				return toolErr(ctx, err), nil
			}
			batchID = &bid
		}
		bID, err := svc.Strategy.StageLRA(ctx, instID, argString(req, "artifact_key"), json.RawMessage(payloadStr), batchID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{
			"staged":        true,
			"batch_id":      bID,
			"artifact_key":  argString(req, "artifact_key"),
			"artifact_type": "living_reality_assessment",
			"note":          "Present this batch_id to the user for review. Call commit_batch only after explicit confirmation.",
		})
	})

	// update_lra — stage an update to an existing LRA.
	s.AddTool(mcp.NewTool("update_lra",
		mcp.WithDescription("USE WHEN you need to update an existing LRA artifact — e.g. to revise findings or update strategic alignment. Stages a mutation; call commit_batch after review."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_key", mcp.Required(), mcp.Description("LRA artifact key to update")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("Updated LRA JSON payload")),
		mcp.WithString("batch_id", mcp.Description("Optional batch UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		payloadStr := argString(req, "payload")
		if !json.Valid([]byte(payloadStr)) {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("payload must be valid JSON")), nil
		}
		var batchID *uuid.UUID
		if bStr := argString(req, "batch_id"); bStr != "" {
			bid, err := parseUUID(bStr)
			if err != nil {
				return toolErr(ctx, err), nil
			}
			batchID = &bid
		}
		bID, err := svc.Strategy.UpdateLRA(ctx, instID, argString(req, "artifact_key"), json.RawMessage(payloadStr), batchID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{
			"staged":        true,
			"batch_id":      bID,
			"artifact_key":  argString(req, "artifact_key"),
			"artifact_type": "living_reality_assessment",
			"note":          "Present this batch_id to the user for review. Call commit_batch only after explicit confirmation.",
		})
	})

	// get_lra — read the current state of an LRA artifact.
	s.AddTool(mcp.NewTool("get_lra",
		mcp.WithDescription("USE WHEN you need to read the current state of a Living Reality Assessment artifact."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_key", mcp.Required(), mcp.Description("LRA artifact key, e.g. lra-2025-q1")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		raw, err := svc.Strategy.GetLRA(ctx, instID, argString(req, "artifact_key"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mcp.NewToolResultText(string(raw)), nil
	})

	// create_aim_report — stage a new AIM assessment report.
	s.AddTool(mcp.NewTool("create_aim_report",
		mcp.WithDescription("USE WHEN you need to create a post-launch AIM assessment report — captures OKR progress, assumption validations, and strategic insights for a completed cycle. Stages a mutation; call commit_batch after review."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_key", mcp.Required(), mcp.Description("Unique report key, e.g. aim-report-2025-q1")),
		mcp.WithString("payload", mcp.Required(), mcp.Description("Assessment report JSON payload conforming to assessment_report_schema")),
		mcp.WithString("batch_id", mcp.Description("Optional batch UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		payloadStr := argString(req, "payload")
		if !json.Valid([]byte(payloadStr)) {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("payload must be valid JSON")), nil
		}
		var batchID *uuid.UUID
		if bStr := argString(req, "batch_id"); bStr != "" {
			bid, err := parseUUID(bStr)
			if err != nil {
				return toolErr(ctx, err), nil
			}
			batchID = &bid
		}
		bID, err := svc.Strategy.StageAIMReport(ctx, instID, argString(req, "artifact_key"), json.RawMessage(payloadStr), batchID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{
			"staged":        true,
			"batch_id":      bID,
			"artifact_key":  argString(req, "artifact_key"),
			"artifact_type": "assessment_report",
			"note":          "Present this batch_id to the user for review. Call commit_batch only after explicit confirmation.",
		})
	})

	// get_aim_summary — AIM phase overview for an instance.
	s.AddTool(mcp.NewTool("get_aim_summary",
		mcp.WithDescription("USE WHEN you need an overview of the AIM phase for an instance — lists all LRAs, assessment reports, and trigger configs with counts."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		summary, err := svc.Strategy.GetAIMSummary(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(summary)
	})
}

// ---------------------------------------------------------------------------
// Phase F: Validation tools
// ---------------------------------------------------------------------------

func registerValidationTools(s *server.MCPServer, svc Services) {
	registerArtifactValidationTools(s, svc)
	registerRelationshipValidationTools(s, svc)
}

// registerArtifactValidationTools registers payload/instance schema validation tools.
func registerArtifactValidationTools(s *server.MCPServer, svc Services) {
	// validate_artifact — validate a single JSON payload against its EPF schema.
	s.AddTool(mcp.NewTool("validate_artifact",
		mcp.WithDescription("USE WHEN you want to validate a JSON artifact payload against its EPF schema. Auto-detects the artifact type when not provided. Returns a verdict in structuredContent: `ok` is true when there are no errors, and `findings` enumerates every problem so you can apply your own threshold. Finding problems is a successful call, not an error. It checks against the newest schema version the server has, not an instance's pinned version, so for an instance still pinned to an older version it can accept a value that validate_instance rejects; validate_instance names the version it used, and upgrade_instance_schema moves the pin."),
		mcp.WithString("payload", mcp.Required(), mcp.Description("JSON payload of the artifact to validate")),
		mcp.WithString("artifact_type", mcp.Description("EPF artifact type (e.g. feature, north_star). Auto-detected when omitted.")),
		withVerdictOutput(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		payloadStr := argString(req, "payload")
		if !json.Valid([]byte(payloadStr)) {
			detail := embedded.ValidationResult{
				Valid:  false,
				Errors: []string{"payload is not valid JSON"},
			}
			return verdictResult(verdict.New(1, []verdict.Finding{{
				Severity: verdict.SeverityError,
				Rule:     "payload.invalid_json",
				Message:  "payload is not valid JSON",
			}}).WithSummary("payload is not valid JSON"), detail)
		}

		// Use registry-backed schema source when available.
		var source embedded.SchemaSource
		if svc.Schema != nil {
			source = schemadom.NewRegistrySchemaSource(ctx, svc.Schema, "", "standard")
		}
		result := embedded.ValidateArtifactWithSource(argString(req, "artifact_type"), []byte(payloadStr), source)

		v := verdict.New(1, findingsFromValidation("", result))
		if v.OK {
			v = v.WithSummary("payload is valid against the %s schema", result.ArtifactType)
		} else {
			v = v.WithSummary("payload is invalid against the %s schema: %s",
				result.ArtifactType, v.Summary)
		}
		return verdictResult(v, result)
	})

	// validate_instance — validate all artifacts in an instance against their schemas.
	s.AddTool(mcp.NewTool("validate_instance",
		mcp.WithDescription("USE WHEN you need a full validation report for all artifacts in a strategy instance — schema validation for each artifact type. Returns a verdict in structuredContent, always complete. NOTE: `ok` is false whenever any artifact is invalid, so on an instance with a tolerated backlog it is false on every call and carries no signal — gate on `findings` (each has a stable key/rule/path) rather than on `ok`. The text is the per-artifact detail when it fits max_chars (default 12000, cap 40000); when it does not, a summary of the invalid artifacts with their first errors, saying truncated."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("full", mcp.Description(`Set to "true" to use the 40000-character cap instead of the default 12000 for the text.`)),
		mcp.WithString("max_chars", mcp.Description("Budget for the text in characters (default 12000, cap 40000)")),
		withVerdictOutput(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		artifacts, err := svc.Strategy.ListCurrentArtifacts(ctx, instID, "")
		if err != nil {
			return toolErr(ctx, err), nil
		}

		// Validate against the instance's schema version when the registry is available.
		var source embedded.SchemaSource
		var selected instanceSchema
		if inst, instErr := svc.Instance.GetInstance(ctx, instID); instErr == nil {
			selected = resolveInstanceSchema(ctx, svc, inst)
			source = selected.source
		} else {
			selected = instanceSchema{used: embeddedSchemaVersion()}
		}

		type artifactValidation struct {
			ArtifactKey string `json:"artifact_key"`
			embedded.ValidationResult
		}
		results := make([]artifactValidation, 0, len(artifacts))
		totalValid, totalInvalid := 0, 0
		for _, a := range artifacts {
			r := embedded.ValidateArtifactWithSource(a.ArtifactType, a.Payload, source)
			results = append(results, artifactValidation{
				ArtifactKey:      a.ArtifactKey,
				ValidationResult: r,
			})
			if r.Valid {
				totalValid++
			} else {
				totalInvalid++
			}
		}
		findings := make([]verdict.Finding, 0)
		for i := range results {
			findings = append(findings, findingsFromValidation(results[i].ArtifactKey, results[i].ValidationResult)...)
		}

		v := verdict.New(len(artifacts), findings).
			WithSummary("%d of %d artifacts invalid", totalInvalid, len(artifacts))
		if note := selected.versionNote(); note != "" {
			v = v.WithSummary("%d of %d artifacts invalid, %s", totalInvalid, len(artifacts), note)
		}
		detail := map[string]any{
			"instance_id":             instID,
			"artifact_count":          len(artifacts),
			"valid_count":             totalValid,
			"invalid_count":           totalInvalid,
			"schema_version_used":     selected.used,
			"embedded_schema_version": embeddedSchemaVersion(),
			"results":                 results,
		}
		budget, capped := strategyread.NormaliseBudget(requestBudget(req))
		if fitsBudget(detail, budget) {
			return verdictResult(v, detail)
		}

		type compactResult struct {
			ArtifactKey   string   `json:"artifact_key"`
			ArtifactType  string   `json:"artifact_type"`
			SchemaFile    string   `json:"schema_file,omitempty"`
			ErrorCount    int      `json:"error_count"`
			Errors        []string `json:"errors"`
			ErrorsOmitted int      `json:"errors_omitted,omitempty"`
		}
		invalid := make([]compactResult, 0, totalInvalid)
		for _, r := range results {
			if r.Valid {
				continue
			}
			errs, omitted := compactErrors(r.Errors)
			invalid = append(invalid, compactResult{
				ArtifactKey: r.ArtifactKey, ArtifactType: r.ArtifactType, SchemaFile: r.SchemaFile,
				ErrorCount: len(r.Errors), Errors: errs, ErrorsOmitted: omitted,
			})
		}
		shown := strategyread.FitPrefix(invalid, budget-validationFixedChars)
		hints := append(validationHints(len(invalid)-shown, "invalid artifacts", capped),
			"valid artifacts are counted in valid_count and not listed")
		return verdictResult(v, map[string]any{
			"instance_id":             instID,
			"artifact_count":          len(artifacts),
			"valid_count":             totalValid,
			"invalid_count":           totalInvalid,
			"schema_version_used":     selected.used,
			"embedded_schema_version": embeddedSchemaVersion(),
			"results":                 invalid[:shown],
			"results_shown":           shown,
			"results_omitted":         len(invalid) - shown,
			"truncated":               true,
			"max_chars":               budget,
			"hints":                   hints,
		})
	})

	// validate_relationships — check cross-artifact reference integrity.
}

// registerRelationshipValidationTools registers relationship and content-readiness checks.
func registerRelationshipValidationTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("validate_relationships",
		mcp.WithDescription("USE WHEN you need to check cross-artifact reference integrity — verifies that relationship target_keys resolve to actual artifacts in strategy_artifacts. Returns a verdict in structuredContent; each broken reference is one finding keyed by its source artifact."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		withVerdictOutput(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}

		artifacts, err := svc.Strategy.ListCurrentArtifacts(ctx, instID, "")
		if err != nil {
			return toolErr(ctx, err), nil
		}
		resolver := relationshipResolver{knownKeys: make(map[string]bool, len(artifacts))}
		for _, a := range artifacts {
			resolver.knownKeys[a.ArtifactKey] = true
		}
		resolver.embeddedIDs, err = extractEmbeddedIDs(ctx, svc, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}

		type brokenRef struct {
			SourceKey    string `json:"source_key"`
			Relationship string `json:"relationship"`
			TargetKey    string `json:"target_key"`
			TargetType   string `json:"target_type"`
		}
		var broken []brokenRef
		totalChecked := 0

		for _, a := range artifacts {
			rels, err := svc.Strategy.ListRelationships(ctx, instID, a.ArtifactKey)
			if err != nil {
				continue
			}
			for _, r := range rels {
				if r.SourceKey != a.ArtifactKey {
					continue // only check outbound
				}
				totalChecked++
				if !resolver.resolves(r.TargetType, r.TargetKey) {
					broken = append(broken, brokenRef{
						SourceKey:    r.SourceKey,
						Relationship: r.Relationship,
						TargetKey:    r.TargetKey,
						TargetType:   r.TargetType,
					})
				}
			}
		}

		// key is the source artifact and the edge goes in path, rather than
		// adding a related_key field only this tool would populate — the
		// envelope is only useful while it is identical across tools.
		// (key, rule, path) stays unique and stable per broken edge.
		findings := make([]verdict.Finding, 0, len(broken))
		for _, b := range broken {
			findings = append(findings, verdict.Finding{
				Severity: verdict.SeverityError,
				Key:      b.SourceKey,
				Rule:     "relationship.broken_target",
				Path:     "/" + b.Relationship + "/" + b.TargetKey,
				Message: fmt.Sprintf("relationship %q targets %s %q, which does not exist in this instance",
					b.Relationship, b.TargetType, b.TargetKey),
			})
		}

		return verdictResult(
			verdict.New(totalChecked, findings).
				WithSummary("%d of %d relationships have unresolvable targets", len(broken), totalChecked),
			map[string]any{
				"instance_id":           instID,
				"relationships_checked": totalChecked,
				"broken_count":          len(broken),
				"broken":                broken,
				"valid":                 len(broken) == 0,
			})
	})

	// check_content_readiness — score content quality for one or all artifacts.
	s.AddTool(mcp.NewTool("check_content_readiness",
		mcp.WithDescription("USE WHEN you need to score the content quality of an artifact — checks for presence of recommended fields and returns a 0-100 readiness score. Omit artifact_key to check all features in the instance, and to scan every artifact for unmodified framework content: integrity.unmodified_template and integrity.packaged_default are warnings, integrity.canonical_reference is one aggregated info finding per track. With no features the summary reports no score. Returns a verdict in structuredContent, where every missing field is a WARNING finding — readiness never reports `ok: false`, because which score counts as failing is your policy, not the server's. Gate on counts.warning or findings."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("artifact_key", mcp.Description("Optional artifact key. If omitted, scores all features.")),
		withVerdictOutput(),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}

		artifactKey := argString(req, "artifact_key")
		if artifactKey != "" {
			// Single artifact.
			a, err := svc.Strategy.GetCurrentArtifactFull(ctx, instID, artifactKey)
			if err != nil {
				return toolErr(ctx, err), nil
			}
			report := embedded.CheckContentReadiness(a.ArtifactType, a.ArtifactKey, a.Payload)
			return verdictResult(
				verdict.New(1, readinessFindings(report)).
					WithSummary("%s readiness %d/100 (%s)", report.ArtifactKey, report.Score, report.Level),
				report)
		}

		// All features.
		artifacts, err := svc.Strategy.ListCurrentArtifacts(ctx, instID, "feature")
		if err != nil {
			return toolErr(ctx, err), nil
		}
		reports := make([]embedded.ReadinessReport, 0, len(artifacts))
		totalScore := 0
		for _, a := range artifacts {
			r := embedded.CheckContentReadiness(a.ArtifactType, a.ArtifactKey, a.Payload)
			reports = append(reports, r)
			totalScore += r.Score
		}
		avgScore := 0
		if len(artifacts) > 0 {
			avgScore = totalScore / len(artifacts)
		}
		findings := make([]verdict.Finding, 0)
		for _, r := range reports {
			findings = append(findings, readinessFindings(r)...)
		}

		// Readiness is scored for features only, which says nothing about an
		// instance whose content is unmodified framework templates. Scan every
		// artifact for that. The findings are advisory: ok is unchanged.
		integ, err := svc.Strategy.ReportIntegrity(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		findings = append(findings, integrityFindings(integ.Findings)...)

		summary := fmt.Sprintf("no features defined; %d integrity findings across %d artifacts (%s)",
			len(integ.Findings), integ.Scanned, integ.Source)
		detail := map[string]any{
			"instance_id":       instID,
			"feature_count":     len(artifacts),
			"reports":           reports,
			"content_integrity": integ,
		}
		if len(artifacts) > 0 {
			summary = fmt.Sprintf("average readiness %d/100 across %d features; %d integrity findings across %d artifacts",
				avgScore, len(artifacts), len(integ.Findings), integ.Scanned)
			detail["average_score"] = avgScore
		}

		return verdictResult(
			verdict.New(integ.Scanned, findings).WithSummary("%s", summary),
			detail)
	})
}

// relationshipResolver decides whether a relationship target exists.
type relationshipResolver struct {
	knownKeys   map[string]bool // artifact keys of the instance
	embeddedIDs map[string]bool // key result and assumption ids inside roadmaps
}

// resolves reports whether the target exists. Target types that are labels or
// paths rather than artifacts (a track name, a value model path) are not
// checkable and resolve.
func (r relationshipResolver) resolves(targetType, targetKey string) bool {
	switch targetType {
	case "key_result", "assumption":
		return r.embeddedIDs[targetKey]
	case "feature":
		// Feature artifact keys carry a slug (fd-014_business_directory);
		// relationships name the short id (fd-014).
		return r.knownKeys[targetKey] || matchesByPrefix(r.knownKeys, targetKey)
	case "persona":
		return r.knownKeys[targetKey]
	}
	return true
}

// extractEmbeddedIDs collects the ids of key results and assumptions from the
// instance's roadmaps. They are objects inside the roadmap payload, not
// artifacts of their own, so relationship targets of those types resolve here.
func extractEmbeddedIDs(ctx context.Context, svc Services, instID uuid.UUID) (map[string]bool, error) {
	ids := make(map[string]bool)
	for _, artifactType := range []string{"roadmap", "roadmap_recipe"} {
		roadmaps, err := svc.Strategy.ListCurrentArtifacts(ctx, instID, artifactType)
		if err != nil {
			return nil, err
		}
		for _, rm := range roadmaps {
			var payload any
			if err := json.Unmarshal(rm.Payload, &payload); err != nil {
				continue
			}
			for id := range strategyread.RoadmapIDs(payload) {
				ids[id] = true
			}
		}
	}
	return ids, nil
}

// matchesByPrefix checks if any key in the set starts with targetKey followed
// by an underscore. This handles the common case where feature relationships
// use short IDs like "fd-014" but the actual artifact key is
// "fd-014_business_directory".
func matchesByPrefix(knownKeys map[string]bool, targetKey string) bool {
	prefix := targetKey + "_"
	for key := range knownKeys {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Phase F: Export tools
// ---------------------------------------------------------------------------

func registerExportTools(s *server.MCPServer, svc Services) {
	// export_instance_yaml — export all artifacts as EPF YAML directory structure.
	s.AddTool(mcp.NewTool("export_instance_yaml",
		mcp.WithDescription("USE WHEN you need to export all committed artifacts for an instance as EPF-structured YAML files. Returns a list of {rel_path, content} entries matching the EPF directory layout (READY/, FIRE/, AIM/)."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		result, err := svc.Strategy.ExportInstance(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(result)
	})

	// export_feature_yaml — export a single feature artifact as YAML.
	s.AddTool(mcp.NewTool("export_feature_yaml",
		mcp.WithDescription("USE WHEN you need the YAML representation of a single feature artifact — returns {rel_path, content} ready to write to the EPF directory."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("feature_key", mcp.Required(), mcp.Description("Feature artifact key")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		entry, err := svc.Strategy.ExportFeature(ctx, instID, argString(req, "feature_key"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(entry)
	})

	// export_report — formatted Markdown strategy report.
	s.AddTool(mcp.NewTool("export_report",
		mcp.WithDescription("USE WHEN you need a structured Markdown strategy report for an instance — includes artifact inventory, value propositions, value path coverage, and assumptions under test."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		report, err := svc.Strategy.ExportReport(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(report)
	})
}

// ---------------------------------------------------------------------------
// Phase E: Derived read views (cross-artifact queries)
// ---------------------------------------------------------------------------

func registerDerivedReadTools(s *server.MCPServer, svc Services) {
	s.AddTool(mcp.NewTool("get_strategic_context_for_feature",
		mcp.WithDescription("USE WHEN you need full strategic context for a single feature: its artifact payload plus all indexed relationships grouped by type (contributes_to, tests_assumptions, depends_on, enables, in_tracks)."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("feature_key", mcp.Required(), mcp.Description("Feature artifact key, e.g. FIRE/definitions/features/my_feature.yaml")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		result, err := svc.Strategy.GetStrategicContextForFeature(ctx, instID, argString(req, "feature_key"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(result)
	})

	s.AddTool(mcp.NewTool("explain_value_path",
		mcp.WithDescription("USE WHEN you need to see which value model paths a specific feature contributes to (its contributes_to edges)."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
		mcp.WithString("feature_key", mcp.Required(), mcp.Description("Feature artifact key")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		paths, err := svc.Strategy.ExplainValuePath(ctx, instID, argString(req, "feature_key"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{
			"feature_key": argString(req, "feature_key"),
			"value_paths": paths,
			"path_count":  len(paths),
		})
	})

	s.AddTool(mcp.NewTool("get_coverage_analysis",
		mcp.WithDescription("USE WHEN you need a matrix of which value model paths are covered by which features — useful for gap analysis or roadmap review."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		entries, err := svc.Strategy.GetCoverageAnalysis(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{
			"coverage":   entries,
			"path_count": len(entries),
		})
	})

	s.AddTool(mcp.NewTool("get_value_propositions",
		mcp.WithDescription("USE WHEN you need a cross-feature view of what value each feature delivers — all features with their contributes_to value paths."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		propositions, err := svc.Strategy.GetValuePropositions(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{
			"features":      propositions,
			"feature_count": len(propositions),
		})
	})

	s.AddTool(mcp.NewTool("get_assumptions",
		mcp.WithDescription("USE WHEN you need to see all strategic assumptions and which features test each one (tests_assumption relationships)."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		assumptions, err := svc.Strategy.GetAssumptions(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(map[string]any{
			"assumptions":      assumptions,
			"assumption_count": len(assumptions),
		})
	})

	s.AddTool(mcp.NewTool("get_feature_dependencies",
		mcp.WithDescription("USE WHEN you need the full dependency graph for an instance — all depends_on and enables edges between features."),
		mcp.WithString("instance_id", mcp.Required(), mcp.Description("Strategy instance UUID")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		instID, err := parseUUID(argString(req, "instance_id"))
		if err != nil {
			return toolErr(ctx, err), nil
		}
		if err := assertInstanceAccess(ctx, svc, instID); err != nil {
			return toolErr(ctx, err), nil
		}
		graph, err := svc.Strategy.GetFeatureDependencies(ctx, instID)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		return mustJSON(graph)
	})
}

// mustJSON marshals v to JSON and returns a text result, or a tool error on failure.
func mustJSON(v any) (*mcp.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal result: %v", err)), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}

// stageArtifact is a shared helper that stages a mutation and returns the batch_id.
//
// Takes the full Services rather than just *strategy.Service so it can
// authorise the caller against the target instance. This is the single write
// path behind update_north_star, create_feature, update_feature,
// archive_feature and the expanded artifact writers — every one of them
// previously staged a mutation with no access check at all.
func stageArtifact(
	ctx context.Context,
	req mcp.CallToolRequest,
	svc Services,
	artifactKey string,
	artifactType string,
	action string,
) (*mcp.CallToolResult, error) {
	instID, err := parseUUID(argString(req, "instance_id"))
	if err != nil {
		return toolErr(ctx, err), nil
	}
	// Write, not merely access: this is the shared path behind every
	// artifact-authoring tool, so a read-scoped credential must be refused
	// here even though it may read the same instance freely.
	if err := assertInstanceWrite(ctx, svc, instID); err != nil {
		return toolErr(ctx, err), nil
	}

	var payloadRaw json.RawMessage
	payloadStr := argString(req, "payload")
	if payloadStr != "" {
		if !json.Valid([]byte(payloadStr)) {
			return toolErr(ctx, apperror.ErrBadRequest.WithDetail("payload must be valid JSON")), nil
		}
		payloadRaw = json.RawMessage(payloadStr)
	} else {
		payloadRaw = json.RawMessage("{}")
	}

	p := strategy.StageParams{
		InstanceID:   instID,
		ArtifactType: artifactType,
		ArtifactKey:  artifactKey,
		Action:       action,
		Payload:      payloadRaw,
	}

	if batchStr := argString(req, "batch_id"); batchStr != "" {
		bID, err := parseUUID(batchStr)
		if err != nil {
			return toolErr(ctx, err), nil
		}
		p.BatchID = &bID
	}

	batchID, err := svc.Strategy.Stage(ctx, p)
	if err != nil {
		return toolErr(ctx, err), nil
	}

	return mustJSON(map[string]any{
		"staged":       true,
		"batch_id":     batchID,
		"artifact_key": artifactKey,
		"action":       action,
		"note":         "Present this batch_id to the user for review. Call commit_batch only after explicit confirmation.",
	})
}

const (
	searchModeAuto     = "auto"
	searchModeSemantic = "semantic"
	searchModeKeyword  = "keyword"
)

// maxSearchHits is the most hits one search returns, as for keyword search.
const maxSearchHits = 25

// searchStrategy runs the search the mode asks for.
//
// keyword searches the instance's own text; semantic asks Memory and fails
// without it. auto runs both and returns mostly keyword hits: measured on a real
// instance against a bank of 59 management questions, semantic search with the
// question as the query put the sections the bank names in its top 10 for 5 of
// 49 key results, keyword search for 26. A share of the limit still goes to
// semantic hits, which find what the words of the query do not. When Memory is
// not configured, fails, or has no graph for the instance, auto is keyword
// search alone, so a client gets an answer whether or not Memory is up.
func searchStrategy(ctx context.Context, svc Services, instID uuid.UUID, query string, limit int, mode string) ([]*semantic.SearchResult, error) {
	switch mode {
	case searchModeKeyword:
		return keywordSearch(ctx, svc, instID, query, limit)
	case searchModeSemantic:
		hits, err := semanticSearch(ctx, svc, instID, query, limit)
		if err == nil {
			return hits, nil
		}
		if ae := apperror.AsAppError(err); ae != nil && ae.Code == apperror.ErrSemanticUnavailable.Code {
			return nil, apperror.ErrSemanticUnavailable.WithDetail(
				"emergent.memory not configured; call search_strategy without mode, or with mode=keyword, to search the text directly")
		}
		return nil, err
	}

	kw, err := keywordSearch(ctx, svc, instID, query, limit)
	if err != nil {
		return nil, err
	}
	sem, err := semanticSearch(ctx, svc, instID, query, limit)
	switch {
	case err == nil:
	case errors.Is(err, semantic.ErrGraphNotReady):
		slog.InfoContext(ctx, "search_strategy: the instance's graph is not built yet, using keyword search",
			"instance_id", instID)
	default:
		slog.WarnContext(ctx, "search_strategy: semantic search failed, using keyword search",
			"instance_id", instID, "err", err)
	}
	return mergeSearchHits(kw, sem, limit), nil
}

// mergeSearchHits returns up to limit hits: keyword hits first, then semantic
// hits, with a fifth of the limit (at least one, when the limit is two or more)
// kept for the semantic hits. A side with less than its share gives the room to
// the other. A section found both ways is listed once, as the keyword hit.
func mergeSearchHits(kw, sem []*semantic.SearchResult, limit int) []*semantic.SearchResult {
	n := limit
	if n <= 0 {
		n = 10
	}
	if n > maxSearchHits {
		n = maxSearchHits
	}
	semShare := n / 5
	if semShare == 0 && n >= 2 {
		semShare = 1
	}

	type section struct{ artifact, path string }
	inKeyword := make(map[section]bool, len(kw))
	for _, h := range kw {
		inKeyword[section{h.Artifact, h.Path}] = true
	}
	var semOnly []*semantic.SearchResult
	for _, h := range sem {
		if !inKeyword[section{h.Artifact, h.Path}] || h.Artifact == "" {
			semOnly = append(semOnly, h)
		}
	}

	kwTake := min(len(kw), n-semShare)
	semTake := min(len(semOnly), n-kwTake)
	kwTake = min(len(kw), n-semTake)
	out := make([]*semantic.SearchResult, 0, kwTake+semTake)
	out = append(out, kw[:kwTake]...)
	return append(out, semOnly[:semTake]...)
}

// keywordSearch searches the instance's own text and shapes the hits like
// semantic ones.
func keywordSearch(ctx context.Context, svc Services, instID uuid.UUID, query string, limit int) ([]*semantic.SearchResult, error) {
	found, err := svc.Strategy.SearchAuthored(ctx, instID, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*semantic.SearchResult, 0, len(found))
	for _, h := range found {
		out = append(out, &semantic.SearchResult{
			ArtifactType:     h.ArtifactType,
			ArtifactKey:      h.ArtifactKey,
			Snippet:          h.Snippet,
			Score:            h.Score,
			Artifact:         h.ArtifactKey,
			Path:             h.Path,
			SectionSizeChars: h.SizeChars,
			ReadWith:         h.ReadWith,
			Match:            searchModeKeyword,
			MatchedTerms:     h.MatchedTerms,
			MissingTerms:     h.MissingTerms,
		})
	}
	return out, nil
}

// graphNotReady is the answer to a semantic read of an instance whose graph has
// not been built: an empty result with a hint, never an error and never data of
// another instance.
func graphNotReady(err error) (*mcp.CallToolResult, error) {
	return mustJSON(map[string]any{
		"results":         []any{},
		"graph_not_ready": true,
		"hint":            err.Error() + ". Reads of the stored strategy (get_outline, get_section, search_strategy with mode=keyword) are unaffected.",
	})
}

func semanticSearch(ctx context.Context, svc Services, instID uuid.UUID, query string, limit int) ([]*semantic.SearchResult, error) {
	outcome, err := svc.Semantic.SearchStrategyScoped(ctx, instID.String(), query, limit)
	if err != nil {
		return nil, err
	}
	if outcome.ExcludedFramework > 0 || outcome.ExcludedOtherInstance > 0 || outcome.ExcludedNotInGraph > 0 {
		slog.InfoContext(ctx, "search_strategy filtered hits",
			"instance_id", instID, "framework", outcome.ExcludedFramework,
			"not_owned", outcome.ExcludedOtherInstance, "not_in_graph", outcome.ExcludedNotInGraph)
	}
	for _, hit := range outcome.Results {
		hit.Match = searchModeSemantic
		if hit.Artifact == "" {
			continue
		}
		if size, ok := svc.Strategy.SectionSize(ctx, instID, hit.Artifact, hit.Path); ok {
			hit.SectionSizeChars = size
			hit.ReadWith = readWithCall(hit.Artifact, hit.Path)
		}
	}
	return outcome.Results, nil
}
