package mcpserver

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

// An unknown category in the MCP URL leaves the client with core only, so it
// must show up in the logs at warning level, but only once per name: the
// parameter is parsed on every request.
func TestParseURLCategories_UnknownNameWarnsOnce(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	const typo = "admn-test-warn-once"
	ctx := context.Background()
	for range 3 {
		got := parseURLCategories(ctx, []string{"admin," + typo})
		if !got[CategoryAdmin] || got[typo] {
			t.Fatalf("parseURLCategories = %v, want admin only", got)
		}
	}

	if n := strings.Count(buf.String(), "category="+typo); n != 1 {
		t.Errorf("unknown category logged %d times at warning level, want 1\n%s", n, buf.String())
	}
}
