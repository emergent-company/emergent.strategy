package handler

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/uptrace/bun"

	instancedom "github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/instance"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/domain"
)

// countingHook counts the queries that touch a table.
type countingHook struct {
	table string
	n     atomic.Int32
}

func (h *countingHook) BeforeQuery(ctx context.Context, e *bun.QueryEvent) context.Context {
	if strings.Contains(e.Query, h.table) {
		h.n.Add(1)
	}
	return ctx
}

func (h *countingHook) AfterQuery(context.Context, *bun.QueryEvent) {}

// The dashboard cards carry each instance's registered GitHub linkage and its
// consumer repositories, and the consumer repositories of all cards are read
// in one query, not one per card.
func TestDashboardCardsCarryGithubLinkage(t *testing.T) {
	tn := newTenancy(t)
	ctx := importCtx()

	sha := "0123456789abcdef0123456789abcdef01234567"
	if _, err := tn.db.NewUpdate().Model((*domain.StrategyInstance)(nil)).
		Set("github_branch = ?", "develop").
		Set("github_base_path = ?", "docs/EPF").
		Set("github_commit_sha = ?", sha).
		Where("id = ?", tn.instA.ID).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	second := "owner-a/second"
	if _, err := tn.instSvc.ImportInstance(ctx, instancedom.ImportParams{WorkspaceID: tn.wsA2.ID, Name: "Second Of Org A", GithubRepo: &second}); err != nil {
		t.Fatal(err)
	}
	for _, repo := range []string{"acme/app-two", "acme/app-one"} {
		if _, err := tn.db.NewInsert().Model(&domain.InstanceConsumerRepo{InstanceID: tn.instA.ID, GithubRepo: repo, BasePath: "docs/EPF/_instances/a"}).Exec(ctx); err != nil {
			t.Fatal(err)
		}
	}

	hook := &countingHook{table: "instance_consumer_repos"}
	tn.db.AddQueryHook(hook)

	got, err := tn.s.loadAllInstances(asUser(tn.alice))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("alice sees %d instances, want 2", len(got))
	}
	if n := hook.n.Load(); n != 1 {
		t.Errorf("consumer repos read with %d queries for %d cards, want 1", n, len(got))
	}

	for _, inst := range got {
		switch inst.Name {
		case "Instance Of Org A":
			if inst.GithubRepo != "owner-a/repo-a" || inst.GithubBranch != "develop" || inst.GithubBasePath != "docs/EPF" || inst.CommitSHA != "0123456" {
				t.Errorf("card linkage = repo %q branch %q path %q sha %q", inst.GithubRepo, inst.GithubBranch, inst.GithubBasePath, inst.CommitSHA)
			}
			if len(inst.ConsumerRepos) != 2 || inst.ConsumerRepos[0].Repo != "acme/app-one" || inst.ConsumerRepos[1].Repo != "acme/app-two" {
				t.Errorf("consumer repos = %+v, want acme/app-one then acme/app-two", inst.ConsumerRepos)
			}
		case "Second Of Org A":
			if inst.GithubRepo != "owner-a/second" || inst.GithubBranch != "" || inst.CommitSHA != "" || len(inst.ConsumerRepos) != 0 {
				t.Errorf("second card = %+v, want only its repo", inst)
			}
		}
	}
}
