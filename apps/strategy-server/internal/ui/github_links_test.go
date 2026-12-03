package ui

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func render(t *testing.T, c templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	if err := c.Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

// The strategy-directory link follows the registered branch. With no branch it
// goes to the repository's default branch (HEAD) instead of guessing "main".
func TestGithubTreeURL(t *testing.T) {
	cases := []struct{ repo, branch, dir, want string }{
		{"acme/strategy", "develop", "docs/EPF", "https://github.com/acme/strategy/tree/develop/docs/EPF"},
		{"acme/strategy", "", "docs/EPF", "https://github.com/acme/strategy/tree/HEAD/docs/EPF"},
		{"acme/strategy", "feature/x", "/epf/", "https://github.com/acme/strategy/tree/feature/x/epf"},
		{"acme/strategy", "main", "a b", "https://github.com/acme/strategy/tree/main/a%20b"},
	}
	for _, c := range cases {
		if got := GithubTreeURL(c.repo, c.branch, c.dir); got != c.want {
			t.Errorf("GithubTreeURL(%q, %q, %q) = %q, want %q", c.repo, c.branch, c.dir, got, c.want)
		}
	}
}

func TestInstanceCard_StrategyLinkFollowsBranch(t *testing.T) {
	inst := InstanceInfo{ID: "i1", Name: "Acme", GithubRepo: "acme/strategy", GithubBranch: "develop", GithubBasePath: "docs/EPF"}
	html := render(t, instanceCard(inst))
	if !strings.Contains(html, "https://github.com/acme/strategy/tree/develop/docs/EPF") {
		t.Errorf("dashboard card does not link the strategy directory on branch develop:\n%s", html)
	}
	if strings.Contains(html, "/tree/main/") {
		t.Errorf("dashboard card links /tree/main/ for an instance on develop")
	}

	inst.GithubBranch = ""
	html = render(t, instanceCard(inst))
	if !strings.Contains(html, "https://github.com/acme/strategy/tree/HEAD/docs/EPF") {
		t.Errorf("with no registered branch the card should link the default branch (HEAD):\n%s", html)
	}
}

func TestGithubRepoLinkRow_StrategyLinkFollowsBranch(t *testing.T) {
	html := render(t, githubRepoLinkRow(InstanceRepoLink{InstanceName: "Acme", Repo: "acme/strategy", Branch: "develop", BasePath: "docs/EPF"}))
	if !strings.Contains(html, "https://github.com/acme/strategy/tree/develop/docs/EPF") {
		t.Errorf("settings row does not link the strategy directory on branch develop:\n%s", html)
	}
	html = render(t, githubRepoLinkRow(InstanceRepoLink{InstanceName: "Acme", Repo: "acme/strategy", BasePath: "docs/EPF"}))
	if strings.Contains(html, ">main<") || strings.Contains(html, "/tree/main/") {
		t.Errorf("settings row claims branch main when none is registered:\n%s", html)
	}
}

// Registering a repo must not hide the setup guidance while the GitHub App
// is not configured: the repo card is shown in addition to it.
func TestSettings_SetupGuidanceStaysWithRepoLinks(t *testing.T) {
	setup := render(t, githubNotConfiguredCard(GithubConfigStatus{}))
	data := SettingsData{RepoLinks: []InstanceRepoLink{{InstanceName: "Acme", Repo: "acme/strategy"}}}
	html := render(t, SettingsContent(data))
	if !strings.Contains(html, "acme/strategy") {
		t.Fatalf("settings page does not show the registered repo:\n%s", html)
	}
	if !strings.Contains(html, setup) {
		t.Errorf("settings page hides the GitHub setup guidance once a repo is registered")
	}
}
