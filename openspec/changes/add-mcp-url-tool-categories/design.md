# Design

## Context

See proposal.md for the motivation. Today the visible categories live in per-session state on the server (`toolFilterState`, keyed by the MCP session id), filled by `set_tool_filter` and by auto-activation when a tool is called. `tools/list` is shaped by a `WithToolFilter` callback that reads that state. The handler is mcp-go's `StreamableHTTPServer`, which runs an optional `HTTPContextFunc` on every POST before the message is handled.

## Goals / Non-Goals

**Goals:**
- A client that cannot react to `tools/list_changed` can still see the categories it needs from its first `tools/list`.
- No change for clients that do not pass the parameter.

**Non-Goals:**
- Changing the default category set for everyone.
- Making the filter an access control. It stays a context-window optimisation (package doc of `tool_filter.go`).

## Decisions

**D1. Read the parameter on every request, not once per session.** An `HTTPContextFunc` parses `categories` from the request URL and stores the validated set in the request context. The tool filter, `list_tool_categories`, `set_tool_filter` and auto-activation all read the union of the session's set and the context's set.
Alternative: seed the session state from the URL in an `OnRegisterSession` hook. Rejected: for POST sessions mcp-go registers the session only after the `initialize` response is written, the hook runs once, and the state is lost on server restart while the client keeps its URL. Reading the URL per request has none of these problems and needs no state.

**D2. Validate against the known categories.** Names are trimmed and lower-cased; `all` expands to every category; unknown names are dropped and logged as a warning, once per name for the life of the process, so a typo is visible in the logs without a warning on every request. An empty or missing parameter adds nothing.

**D3. Auto-activation does not announce a change for a category the URL already shows.** Otherwise every call to a URL category would send a needless `tools/list_changed`.

**D4. Read-only filtering is unchanged.** It runs on the merged set, so a URL category cannot surface a write tool to a read-only credential, and the write gate still refuses the call.

## Risks / Trade-offs

- [A client asks for `all` and fills its context with about 150 tools] → documented; recommend naming only the categories needed.
- [The query string appears in access logs] → it holds only category names, no secrets.

## Migration Plan

None. The parameter is optional. Clients opt in by changing their configured URL; removing it restores today's behaviour.
