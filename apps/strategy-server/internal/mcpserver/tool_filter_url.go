package mcpserver

// Tool categories chosen in the MCP URL
// (openspec/changes/add-mcp-url-tool-categories, issue #158).
//
// Some MCP clients never re-fetch tools/list after tools/list_changed, and a
// reconnect starts a new session back at core, so set_tool_filter cannot help
// them. They can instead connect to /mcp?categories=admin,authoring. The
// parameter is read on every request (see urlCategoriesContext), so it needs
// no session state, holds from the first tools/list of a session and survives
// reconnects and server restarts.
//
// Like the rest of the filter this shapes tools/list only. It grants nothing:
// read-only filtering and the write gate are applied as before.

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
)

// URLCategoriesParam is the query parameter on the MCP endpoint that names
// the tool categories to show.
const URLCategoriesParam = "categories"

type urlCategoriesKey struct{}

// urlCategoriesContext is the HTTPContextFunc for the MCP handler. It stores
// the validated categories named in the request URL in the context.
func urlCategoriesContext(ctx context.Context, r *http.Request) context.Context {
	if r == nil || r.URL == nil {
		return ctx
	}
	cats := parseURLCategories(ctx, r.URL.Query()[URLCategoriesParam])
	if len(cats) == 0 {
		return ctx
	}
	return context.WithValue(ctx, urlCategoriesKey{}, cats)
}

// parseURLCategories turns the raw parameter values (each possibly
// comma-separated) into a set of known category names. "all" expands to every
// category; unknown names are dropped.
func parseURLCategories(ctx context.Context, values []string) map[string]bool {
	known := make(map[string]bool, len(CategoryOrder))
	for _, c := range CategoryOrder {
		known[c] = true
	}

	out := make(map[string]bool)
	for _, v := range values {
		for _, name := range strings.Split(v, ",") {
			name = strings.ToLower(strings.TrimSpace(name))
			switch {
			case name == "":
				continue
			case name == "all":
				for _, c := range CategoryOrder {
					out[c] = true
				}
			case known[name]:
				out[name] = true
			default:
				warnUnknownURLCategory(ctx, name)
			}
		}
	}
	return out
}

// urlCategories returns the categories named in the request URL, or nil.
func urlCategories(ctx context.Context) map[string]bool {
	cats, _ := ctx.Value(urlCategoriesKey{}).(map[string]bool)
	return cats
}

// activeFor returns the categories visible to this request: the session's own
// set (core included) plus any named in the MCP URL.
func (s *toolFilterState) activeFor(ctx context.Context, sessionID string) map[string]bool {
	active := s.activeCategories(sessionID)
	for c := range urlCategories(ctx) {
		active[c] = true
	}
	return active
}

// warnedURLCategories holds the unknown category names already logged, so a
// client whose URL has a typo produces one warning, not one per request.
var warnedURLCategories sync.Map

// warnUnknownURLCategory logs an unknown category name from the MCP URL once
// per name for the life of the process. A typo such as "admn" otherwise
// leaves the client with core only and nothing in the logs to say why.
func warnUnknownURLCategory(ctx context.Context, name string) {
	if _, seen := warnedURLCategories.LoadOrStore(name, struct{}{}); seen {
		return
	}
	slog.WarnContext(ctx, "tool filter: ignoring unknown category in MCP URL",
		"category", name, "param", URLCategoriesParam)
}
