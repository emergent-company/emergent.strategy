package mcpserver_test

// Tests for choosing tool categories in the MCP URL
// (openspec/changes/add-mcp-url-tool-categories, issue #158).
//
// Some clients (Claude Desktop and Claude Code through mcp-remote) never
// re-fetch tools/list after tools/list_changed, and a reconnect starts a new
// session back at core. A category named in ?categories= must therefore be
// visible from the very first tools/list of every session opened through that
// URL. Like tool_filter_behaviour_test.go these run without Postgres.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/mcpserver"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/web"
)

// newURLFilterServer serves the production HTTP handler (not a bare
// StreamableHTTPServer) so the URL parsing under test is the one /mcp uses.
func newURLFilterServer(t *testing.T, p *web.Principal) *httptest.Server {
	t.Helper()
	h := mcpserver.NewHTTPHandler(mcpserver.NewMCPServerForIntrospection())
	if p != nil {
		h = withPrincipal(h, p)
	}
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func newURLFilterClient(t *testing.T, ts *httptest.Server, query string) *filterClient {
	t.Helper()
	c := &filterClient{t: t, url: ts.URL + "/mcp" + query}
	c.initialize()
	return c
}

// toolsIn returns the names of every registered tool in a category.
func toolsIn(category string) []string {
	var out []string
	for name, cat := range mcpserver.ToolCategories {
		if cat == category {
			out = append(out, name)
		}
	}
	return out
}

func assertCategoryVisible(t *testing.T, visible map[string]bool, category string) {
	t.Helper()
	for _, name := range toolsIn(category) {
		if !visible[name] {
			t.Errorf("%s (%s) is missing from tools/list", name, category)
		}
	}
}

func assertCategoryHidden(t *testing.T, visible map[string]bool, category string) {
	t.Helper()
	for _, name := range toolsIn(category) {
		if visible[name] {
			t.Errorf("%s (%s) is in tools/list but its category was not requested", name, category)
		}
	}
}

func TestURLCategories_VisibleOnFirstList(t *testing.T) {
	ts := newURLFilterServer(t, nil)
	c := newURLFilterClient(t, ts, "?categories=admin")

	got := c.listTools()
	if !got["sync_to_github"] {
		t.Fatal("sync_to_github is not in the first tools/list of a session opened with ?categories=admin")
	}
	assertCategoryVisible(t, got, mcpserver.CategoryCore)
	assertCategoryVisible(t, got, mcpserver.CategoryAdmin)
	assertCategoryHidden(t, got, mcpserver.CategoryAuthoring)
	assertCategoryHidden(t, got, mcpserver.CategoryKnowledge)
}

func TestURLCategories_NewSessionThroughSameURL(t *testing.T) {
	ts := newURLFilterServer(t, nil)
	newURLFilterClient(t, ts, "?categories=admin,authoring")

	// A reconnect is a fresh initialize through the same URL.
	again := newURLFilterClient(t, ts, "?categories=admin,authoring")
	got := again.listTools()
	assertCategoryVisible(t, got, mcpserver.CategoryAdmin)
	assertCategoryVisible(t, got, mcpserver.CategoryAuthoring)
}

func TestURLCategories_All(t *testing.T) {
	ts := newURLFilterServer(t, nil)
	c := newURLFilterClient(t, ts, "?categories=all")

	got := c.listTools()
	for name := range mcpserver.ToolCategories {
		if !got[name] {
			t.Errorf("%s is missing from tools/list with ?categories=all", name)
		}
	}
}

func TestURLCategories_NoParameterIsCoreOnly(t *testing.T) {
	ts := newURLFilterServer(t, nil)
	c := newURLFilterClient(t, ts, "")

	got := c.listTools()
	assertCategoryVisible(t, got, mcpserver.CategoryCore)
	for _, cat := range mcpserver.CategoryOrder {
		if cat != mcpserver.CategoryCore {
			assertCategoryHidden(t, got, cat)
		}
	}
}

func TestURLCategories_UnknownNameIgnored(t *testing.T) {
	ts := newURLFilterServer(t, nil)
	c := newURLFilterClient(t, ts, "?categories=nonsense,%20Admin%20")

	got := c.listTools()
	assertCategoryVisible(t, got, mcpserver.CategoryCore)
	assertCategoryVisible(t, got, mcpserver.CategoryAdmin)
	assertCategoryHidden(t, got, mcpserver.CategoryAuthoring)
}

func TestURLCategories_SetToolFilterAdds(t *testing.T) {
	ts := newURLFilterServer(t, nil)
	c := newURLFilterClient(t, ts, "?categories=admin")

	c.call(1, "set_tool_filter", map[string]any{"categories": []string{"aim"}})
	got := c.listTools()
	assertCategoryVisible(t, got, mcpserver.CategoryAdmin)
	assertCategoryVisible(t, got, mcpserver.CategoryAIM)
}

func TestURLCategories_ListToolCategoriesReportsActive(t *testing.T) {
	ts := newURLFilterServer(t, nil)
	c := newURLFilterClient(t, ts, "?categories=admin")

	text := callText(t, c, "list_tool_categories")
	var cats []mcpserver.CategoryInfo
	if err := json.Unmarshal([]byte(text), &cats); err != nil {
		t.Fatalf("list_tool_categories: parse: %v\n%s", err, text)
	}
	for _, ci := range cats {
		want := ci.Name == mcpserver.CategoryCore || ci.Name == mcpserver.CategoryAdmin
		if ci.Active != want {
			t.Errorf("category %s: active=%v, want %v", ci.Name, ci.Active, want)
		}
	}
}

func TestURLCategories_ReadOnlySeesNoWriteTools(t *testing.T) {
	p := &web.Principal{
		User:     &web.User{ID: web.DevUser.ID},
		TokenID:  ptr(uuid.New()),
		ReadOnly: true,
	}
	ts := newURLFilterServer(t, p)
	c := newURLFilterClient(t, ts, "?categories=authoring,admin")

	got := c.listTools()
	for name := range got {
		if mcpserver.AccessFor(name) == mcpserver.AccessWrite {
			t.Errorf("read-only credential sees write tool %s through ?categories=", name)
		}
	}
	if !got["list_tool_categories"] {
		t.Error("core read tools are missing for the read-only credential")
	}
}

// callText calls a tool and returns the text of its first content item.
func callText(t *testing.T, c *filterClient, tool string) string {
	t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, tool)
	req, _ := http.NewRequest(http.MethodPost, c.url, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Mcp-Session-Id", c.sessionID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	defer resp.Body.Close() //nolint:errcheck
	raw, _ := io.ReadAll(resp.Body)

	var envelope struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(jsonRPCPayload(raw), &envelope); err != nil || len(envelope.Result.Content) == 0 {
		t.Fatalf("call %s: parse: %v\nbody: %s", tool, err, strings.TrimSpace(string(raw)))
	}
	return envelope.Result.Content[0].Text
}
