package mcpserver_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func deliveryWorkPackage(id string, targets map[string]any, crs ...map[string]any) map[string]any {
	p := map[string]any{
		"id": id, "title": "Work " + id, "intent": "Deliver part of the roadmap for " + id + ".",
		"track": "product", "status": "executing", "risk_class": "low",
		"targets": targets,
		"source":  map[string]any{"authoring_tool": "openspec"},
	}
	if len(crs) > 0 {
		list := make([]any, len(crs))
		for i, c := range crs {
			list[i] = c
		}
		p["delivery"] = map[string]any{"change_requests": list}
	}
	return p
}

// get_kr_delivery follows a Key Result through its value model target, the
// definitions serving it and their work packages to the repositories those
// work packages' change requests are in.
func TestMCP_GetKRDelivery_TracesKeyResultsToRepositories(t *testing.T) {
	svc := buildSvc(t)
	c := newMCPClient(t, svc)

	target := func(path string) map[string]any {
		return map[string]any{"track": "product", "component_path": path}
	}
	roadmap := map[string]any{"roadmap": map[string]any{"tracks": map[string]any{"product": map[string]any{
		"okrs": []any{map[string]any{"id": "okr-p-1", "key_results": []any{
			map[string]any{"id": "kr-p-001", "description": "search", "value_model_target": target("Product.Core.Search")},
			map[string]any{"id": "kr-p-002", "description": "no target"},
		}}},
	}}}}
	_, instID := seedInstance(t, svc, "kd-owner-"+uuid.New().String()[:8], map[string]any{
		"roadmap_recipe":      roadmap,
		"value_model_product": fitnessValueModel(),
		"fd-001_search":       fitnessFeature("fd-001", "in-progress", "Product.Core.Search.Fuzzy"),
		"wp-001": deliveryWorkPackage("wp-001", map[string]any{"definition_ids": []any{"fd-001"}},
			map[string]any{"repository": "acme/fleet", "number": 12, "url": "https://code.example/acme/fleet/pull/12", "state": "merged", "merged_at": "2026-03-02T14:05:00Z"}),
		"wp-002": deliveryWorkPackage("wp-002", map[string]any{"kr_ids": []any{"kr-p-002"}}),
	})

	_, text, isErr := rawToolCall(t, c, 1, "get_kr_delivery", map[string]any{"instance_id": instID.String()})
	if isErr {
		t.Fatalf("get_kr_delivery failed: %s", text)
	}
	var out struct {
		KRsTotal      int `json:"krs_total"`
		WithWPs       int `json:"krs_with_work_packages"`
		WithCRs       int `json:"krs_with_change_requests"`
		WithoutTarget int `json:"krs_without_resolved_target"`
		KeyResults    []struct {
			ID           string   `json:"id"`
			Target       string   `json:"target"`
			Definitions  []string `json:"definitions"`
			WorkPackages []struct {
				Key        string   `json:"key"`
				ReachedVia []string `json:"reached_via"`
			} `json:"work_packages"`
			Repositories []struct {
				Repository string `json:"repository"`
				Merged     int    `json:"merged"`
			} `json:"repositories"`
			Without []string `json:"work_packages_without_change_requests"`
		} `json:"key_results"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode: %v\n%s", err, text)
	}
	if out.KRsTotal != 2 || out.WithWPs != 2 || out.WithCRs != 1 || out.WithoutTarget != 1 {
		t.Errorf("counts = %+v", out)
	}
	byID := map[string]int{}
	for i, k := range out.KeyResults {
		byID[k.ID] = i
	}
	k1 := out.KeyResults[byID["kr-p-001"]]
	if k1.Target != "resolved" || len(k1.Repositories) != 1 || k1.Repositories[0].Repository != "acme/fleet" || k1.Repositories[0].Merged != 1 {
		t.Errorf("kr-p-001 = %+v", k1)
	}
	if len(k1.WorkPackages) != 1 || k1.WorkPackages[0].ReachedVia[0] != "definition:fd-001" {
		t.Errorf("kr-p-001 work packages = %+v", k1.WorkPackages)
	}
	k2 := out.KeyResults[byID["kr-p-002"]]
	if k2.Target != "no_component_path" || len(k2.Without) != 1 || k2.Without[0] != "wp-002" {
		t.Errorf("kr-p-002 = %+v", k2)
	}

	_, text, isErr = rawToolCall(t, c, 2, "get_kr_delivery", map[string]any{"instance_id": instID.String(), "repository": "acme/fleet"})
	if isErr {
		t.Fatalf("filtered call failed: %s", text)
	}
	out.KeyResults = nil
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.KeyResults) != 1 || out.KeyResults[0].ID != "kr-p-001" {
		t.Errorf("repository filter kept %+v, want only kr-p-001", out.KeyResults)
	}
}
