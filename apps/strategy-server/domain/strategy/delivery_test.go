package strategy_test

import (
	"reflect"
	"testing"

	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/strategy"
)

func cr(repo string, number int, state string) map[string]any {
	out := map[string]any{"repository": repo, "number": float64(number), "url": "https://code.example/" + repo + "/pull/x", "state": state}
	if state == "merged" {
		out["merged_at"] = "2026-03-02T14:05:00Z"
	}
	return out
}

func wp(key string, targets map[string]any, crs ...map[string]any) strategy.DeliveryWorkPackage {
	p := map[string]any{"id": key, "title": "title " + key, "status": "executing", "targets": targets}
	if len(crs) > 0 {
		list := make([]any, len(crs))
		for i, c := range crs {
			list[i] = c
		}
		p["delivery"] = map[string]any{"change_requests": list}
	}
	return strategy.DeliveryWorkPackage{Key: key, Payload: p}
}

func list(s ...string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func featureWithID(id string, paths ...string) strategy.FitnessContributor {
	f := feature(id+"_file", "in-progress", paths...)
	f.Payload["id"] = id
	return f
}

func onlyKR(t *testing.T, rep strategy.DeliveryReport, id string) strategy.KRDelivery {
	t.Helper()
	for _, k := range rep.KeyResults {
		if k.ID == id {
			return k
		}
	}
	t.Fatalf("no Key Result %s in %+v", id, rep.KeyResults)
	return strategy.KRDelivery{}
}

// The three ways a work package reaches a Key Result, and the repositories read
// off its change requests.
func TestAnalyzeKRDelivery_FollowsTheChainToRepositories(t *testing.T) {
	models := []strategy.FitnessModel{productModel("vm")}
	defs := []strategy.FitnessContributor{
		featureWithID("fd-001", "Product.Core.Search.Fuzzy"), // at or below the target: serves it
		featureWithID("fd-002", "Product.Core"),              // only above it: does not
	}
	wps := []strategy.DeliveryWorkPackage{
		wp("wp-def", map[string]any{"definition_ids": list("fd-001")},
			cr("acme/fleet", 12, "merged"), cr("acme/fleet", 14, "open")),
		wp("wp-path", map[string]any{"value_model_paths": list("Product.Core.Search.Exact")},
			cr("acme/billing", 3, "open")),
		wp("wp-kr", map[string]any{"kr_ids": list("kr-1")}),
		wp("wp-parent", map[string]any{"definition_ids": list("fd-002")}, cr("acme/other", 1, "merged")),
		wp("wp-elsewhere", map[string]any{"value_model_paths": list("Product.Edge.Api")}, cr("acme/other", 2, "merged")),
	}
	rep := strategy.AnalyzeKRDelivery(roadmapWith(kr("kr-1", "Product.Core.Search")), models, defs, wps)

	k := onlyKR(t, rep, "kr-1")
	if k.Target != strategy.KRTargetResolved {
		t.Fatalf("target = %q, want resolved", k.Target)
	}
	if !reflect.DeepEqual(k.Definitions, []string{"fd-001"}) {
		t.Errorf("definitions = %v, want only the one at or below the target", k.Definitions)
	}
	via := map[string][]string{}
	for _, w := range k.WorkPackages {
		via[w.Key] = w.ReachedVia
	}
	want := map[string][]string{
		"wp-def":  {"definition:fd-001"},
		"wp-path": {"value_model_path:Product.Core.Search.Exact"},
		"wp-kr":   {"kr_id"},
	}
	if !reflect.DeepEqual(via, want) {
		t.Errorf("work packages = %v, want %v", via, want)
	}
	wantRepos := []strategy.RepositoryDelivery{
		{Repository: "acme/billing", Open: 1, WorkPackages: []string{"wp-path"}},
		{Repository: "acme/fleet", Merged: 1, Open: 1, WorkPackages: []string{"wp-def"}},
	}
	if !reflect.DeepEqual(k.Repositories, wantRepos) {
		t.Errorf("repositories = %+v, want %+v", k.Repositories, wantRepos)
	}
	if !reflect.DeepEqual(k.WithoutChangeRequests, []string{"wp-kr"}) {
		t.Errorf("without change requests = %v, want [wp-kr]", k.WithoutChangeRequests)
	}
	if rep.KRsTotal != 1 || rep.KRsWithWorkPackages != 1 || rep.KRsWithChangeRequests != 1 || rep.KRsWithoutTarget != 0 {
		t.Errorf("counts = %+v", rep)
	}
}

// A Key Result without a resolvable target is reached only through kr_ids, and
// is counted as such.
func TestAnalyzeKRDelivery_KRWithoutTargetIsReachedOnlyByKRIDs(t *testing.T) {
	models := []strategy.FitnessModel{productModel("vm")}
	defs := []strategy.FitnessContributor{featureWithID("fd-001", "Product.Core.Search")}
	wps := []strategy.DeliveryWorkPackage{
		wp("wp-def", map[string]any{"definition_ids": list("fd-001")}, cr("acme/fleet", 1, "merged")),
		wp("wp-kr", map[string]any{"kr_ids": list("kr-none")}, cr("acme/fleet", 2, "open")),
	}
	rep := strategy.AnalyzeKRDelivery(
		roadmapWith(kr("kr-none", ""), kr("kr-bad", "Product.Core.Nowhere")), models, defs, wps)

	none := onlyKR(t, rep, "kr-none")
	if none.Target != strategy.KRTargetNoPath {
		t.Errorf("kr-none target = %q", none.Target)
	}
	if len(none.WorkPackages) != 1 || none.WorkPackages[0].Key != "wp-kr" {
		t.Errorf("kr-none work packages = %+v, want only wp-kr", none.WorkPackages)
	}
	bad := onlyKR(t, rep, "kr-bad")
	if bad.Target != strategy.KRTargetNotInModel || len(bad.WorkPackages) != 0 {
		t.Errorf("kr-bad = %+v", bad)
	}
	if rep.KRsWithoutTarget != 2 || rep.KRsWithWorkPackages != 1 {
		t.Errorf("counts = %+v", rep)
	}
}

// Repositories come only from change requests, in a stable order.
func TestChangeRequests_ReadsDeliveryInRepositoryOrder(t *testing.T) {
	got := strategy.ChangeRequests(map[string]any{"delivery": map[string]any{"change_requests": []any{
		cr("acme/fleet", 14, "open"), cr("acme/billing", 3, "open"), cr("acme/fleet", 12, "merged"),
		map[string]any{"number": float64(9), "state": "open"},
	}}})
	if len(got) != 3 || got[0].Repository != "acme/billing" || got[1].Number != 12 || got[2].Number != 14 {
		t.Fatalf("change requests = %+v", got)
	}
	if got[1].MergedAt != "2026-03-02T14:05:00Z" || got[1].State != "merged" {
		t.Errorf("merged entry = %+v", got[1])
	}
	if strategy.ChangeRequests(map[string]any{}) == nil {
		t.Error("no delivery block gives an empty list, not nil")
	}
}
