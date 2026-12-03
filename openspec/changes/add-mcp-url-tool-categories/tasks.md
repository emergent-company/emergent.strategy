# Tasks

## 1. URL categories in the tool filter

- [x] 1.1 Write failing tests in `internal/mcpserver` for the spec scenarios (URL categories listed on the first `tools/list`, new session through the same URL, `all`, no parameter, unknown name ignored, `set_tool_filter` adds to URL categories, read-only credential sees no write tools) and verify they fail
- [x] 1.2 Parse and validate the `categories` query parameter into the request context, and merge it into the active set used by the tool filter, `list_tool_categories`, `set_tool_filter` and auto-activation. Verify the tests from 1.1 pass
- [x] 1.3 Mutation-check: remove the merge in the tool filter, confirm it compiles and that the URL-category tests fail; restore

## 2. Documentation and checks

- [x] 2.1 Document the parameter and an `mcp-remote` example in `apps/strategy-server/AGENTS.md` (MCP Server section). Verify the example URL matches the parameter name in the code
- [x] 2.2 Run `task selfmodel:generate` (or its underlying command) and verify `self-model.json` is unchanged or committed
- [x] 2.3 Run `go test ./...` and the linter in `apps/strategy-server` and `openspec validate add-mcp-url-tool-categories --strict`. Verify all pass and compare with the baseline

## Workflow follow-up

- Archive the change after merge with the openspec archive workflow.
