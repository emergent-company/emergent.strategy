# Proposal

## Why

A new MCP session sees only the core tools. Other categories are switched on per session with `set_tool_filter`, and the server then sends `notifications/tools/list_changed`. Claude Desktop and Claude Code (through `mcp-remote`) never re-fetch the list after that notification, and a reconnect starts a new session that is back to core. Their users therefore cannot reach tools such as `sync_to_github` (admin) or the authoring and evidence tools at all, except by talking to the server outside the client, which also bypasses the client's own permission prompts (issue #158).

## What Changes

- The MCP endpoint accepts a `categories` query parameter, for example `http://localhost:8090/mcp?categories=admin,authoring`. The named categories are visible in `tools/list` from the first request of every session opened through that URL, with no `set_tool_filter` call and no notification needed.
- `all` in the parameter expands to every category. Unknown names are ignored. `core` stays visible whatever the parameter says.
- `list_tool_categories` reports the categories from the URL as active, and `set_tool_filter` adds to them rather than hiding them.
- The parameter shapes the tool list only. It grants no access: a read-only credential still sees no write tools and is still refused every write.
- Clients that do not pass the parameter see exactly what they see today.

## Capabilities

### New Capabilities
<!-- none -->

### Modified Capabilities
- `strategy-mcp`: adds a requirement for choosing the visible tool categories per connection through the MCP URL.

## Impact

- Code: `apps/strategy-server/internal/mcpserver` (tool filter, HTTP handler construction).
- Docs: `apps/strategy-server/AGENTS.md` (MCP server section and client configuration).
- No change to the tool set, so `self-model.json` is unchanged; regenerated to confirm.
- Clients: Claude Desktop and Claude Code configure `mcp-remote` with the URL including `?categories=...`. Other clients are unaffected.
