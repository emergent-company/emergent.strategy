package strategy

// Key Result delivery: which work packages, change requests and repositories
// deliver each Key Result.
//
// The chain is the one canonical EPF 2.38.0 closes:
//
//	Key Result -> value_model_target -> component <- definitions <- work packages -> change requests -> repositories
//
// A work package reaches a Key Result in one of three ways:
//
//   - kr_id: its targets.kr_ids names the Key Result;
//   - definition: its targets.definition_ids names a definition whose
//     contributes_to lies at or below the Key Result's target;
//   - value_model_path: one of its targets.value_model_paths lies at or below
//     the Key Result's target.
//
// "At or below" is the same rule validate_kr_target_fitness counts as served: a
// definition that contributes only to a broader part of the value model does
// not deliver this Key Result. Repositories are read off the change requests a
// work package records under delivery; they are never declared on their own.
//
// The analysis only reads. It changes no artifact.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/google/uuid"

	"github.com/emergent-company/emergent-strategy/apps/strategy-server/domain/strategyread"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/domain"
	"github.com/emergent-company/emergent-strategy/apps/strategy-server/internal/valuemodel"
)

// Target states of a Key Result in a delivery report.
const (
	KRTargetResolved     = "resolved"
	KRTargetNoPath       = "no_component_path"
	KRTargetNotInModel   = "path_not_in_value_model"
	ReachedViaKRID       = "kr_id"
	ReachedViaDefinition = "definition"
	ReachedViaValuePath  = "value_model_path"
	ChangeRequestMerged  = "merged"
	ChangeRequestOpen    = "open"
)

// ChangeRequest is one entry of a work package's delivery.change_requests.
type ChangeRequest struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	URL        string `json:"url,omitempty"`
	State      string `json:"state"`
	MergedAt   string `json:"merged_at,omitempty"`
}

// DeliveryWorkPackage is a work package as the delivery analysis reads it.
type DeliveryWorkPackage struct {
	Key     string
	Payload map[string]any
}

// WorkPackageDelivery is one work package that reaches a Key Result.
type WorkPackageDelivery struct {
	Key            string          `json:"key"`
	ID             string          `json:"id,omitempty"`
	Title          string          `json:"title,omitempty"`
	Status         string          `json:"status,omitempty"`
	ReachedVia     []string        `json:"reached_via"`
	ChangeRequests []ChangeRequest `json:"change_requests"`
}

// RepositoryDelivery sums up one repository's part in a Key Result.
type RepositoryDelivery struct {
	Repository   string   `json:"repository"`
	Merged       int      `json:"merged"`
	Open         int      `json:"open"`
	WorkPackages []string `json:"work_packages"`
}

// KRDelivery is the delivery of one Key Result.
type KRDelivery struct {
	ID            string `json:"id"`
	Track         string `json:"track"`
	Group         string `json:"group"`
	ObjectiveID   string `json:"objective_id,omitempty"`
	Description   string `json:"description,omitempty"`
	ComponentPath string `json:"component_path,omitempty"`
	// Target is resolved, no_component_path or path_not_in_value_model. Only
	// work packages naming the Key Result in kr_ids reach one whose target is
	// not resolved.
	Target       string                `json:"target"`
	Definitions  []string              `json:"definitions"`
	WorkPackages []WorkPackageDelivery `json:"work_packages"`
	Repositories []RepositoryDelivery  `json:"repositories"`
	// WithoutChangeRequests lists the work packages that reach the Key Result
	// but record no change request yet.
	WithoutChangeRequests []string `json:"work_packages_without_change_requests"`
}

// DeliveryReport is the delivery of every Key Result of a roadmap.
type DeliveryReport struct {
	KRsTotal int // every Key Result in the roadmap
	// KRsWithWorkPackages is how many are reached by at least one work package.
	KRsWithWorkPackages int
	// KRsWithChangeRequests is how many are reached by a work package that
	// records at least one change request.
	KRsWithChangeRequests int
	// KRsWithoutTarget is how many name no resolvable value_model_target, so
	// that only kr_ids can reach them.
	KRsWithoutTarget int
	KeyResults       []KRDelivery
}

// ChangeRequests reads delivery.change_requests from a work package payload.
// Entries without a repository are skipped: a repository is what a reader
// needs, and the schema requires it.
func ChangeRequests(payload map[string]any) []ChangeRequest {
	delivery, _ := payload["delivery"].(map[string]any)
	list, _ := delivery["change_requests"].([]any)
	out := make([]ChangeRequest, 0, len(list))
	for _, v := range list {
		m, _ := v.(map[string]any)
		repo, _ := m["repository"].(string)
		if repo == "" {
			continue
		}
		cr := ChangeRequest{Repository: repo, Number: intOf(m["number"])}
		cr.URL, _ = m["url"].(string)
		cr.State, _ = m["state"].(string)
		cr.MergedAt, _ = m["merged_at"].(string)
		out = append(out, cr)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Repository != out[j].Repository {
			return out[i].Repository < out[j].Repository
		}
		return out[i].Number < out[j].Number
	})
	return out
}

// intOf reads a JSON or YAML number.
func intOf(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}

func strList(m map[string]any, key string) []string {
	list, _ := m[key].([]any)
	out := make([]string, 0, len(list))
	for _, v := range list {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// definitionID is the id a work package's definition_ids names: the payload's
// own id, or the artifact key when the payload carries none.
func definitionID(c FitnessContributor) string {
	if id, ok := c.Payload["id"].(string); ok && id != "" {
		return id
	}
	return c.Key
}

// deliveryDef is a definition with the value model nodes it contributes to.
type deliveryDef struct {
	id    string
	nodes []node
}

// deliveryWP is a work package with its targets and change requests read.
type deliveryWP struct {
	wp        DeliveryWorkPackage
	id        string
	krIDs     map[string]bool
	defIDs    map[string]bool
	pathNodes map[string]node
	crs       []ChangeRequest
}

func readDeliveryDefs(models []FitnessModel, contributors []FitnessContributor) []deliveryDef {
	defs := make([]deliveryDef, 0, len(contributors))
	for _, c := range contributors {
		var nodes []node
		for _, p := range valuemodel.ContributesTo(c.Payload) {
			if n, err := resolveNode(p, models); err == nil {
				nodes = append(nodes, n)
			}
		}
		defs = append(defs, deliveryDef{definitionID(c), nodes})
	}
	return defs
}

func readDeliveryWPs(models []FitnessModel, wps []DeliveryWorkPackage) []deliveryWP {
	read := make([]deliveryWP, 0, len(wps))
	for _, wp := range wps {
		r := deliveryWP{wp: wp, krIDs: map[string]bool{}, defIDs: map[string]bool{}, pathNodes: map[string]node{}}
		r.id, _ = wp.Payload["id"].(string)
		targets, _ := wp.Payload["targets"].(map[string]any)
		for _, id := range strList(targets, "kr_ids") {
			r.krIDs[id] = true
		}
		for _, id := range strList(targets, "definition_ids") {
			r.defIDs[id] = true
		}
		for _, p := range strList(targets, "value_model_paths") {
			if n, err := resolveNode(p, models); err == nil {
				r.pathNodes[p] = n
			}
		}
		r.crs = ChangeRequests(wp.Payload)
		read = append(read, r)
	}
	sort.SliceStable(read, func(i, j int) bool { return read[i].wp.Key < read[j].wp.Key })
	return read
}

// servingDefinitions returns the ids of the definitions that contribute at or
// below target.
func servingDefinitions(defs []deliveryDef, target node) map[string]bool {
	serving := map[string]bool{}
	for _, d := range defs {
		for _, n := range d.nodes {
			if n.within(target) {
				serving[d.id] = true
				break
			}
		}
	}
	return serving
}

// reachedVia lists how a work package reaches a Key Result; empty when it
// does not. target is nil when the Key Result has no resolved target.
func reachedVia(r deliveryWP, krID string, serving map[string]bool, target *node) []string {
	var via []string
	if krID != "" && r.krIDs[krID] {
		via = append(via, ReachedViaKRID)
	}
	for _, id := range sortedKeys(r.defIDs) {
		if serving[id] {
			via = append(via, ReachedViaDefinition+":"+id)
		}
	}
	if target != nil {
		for _, p := range sortedNodeKeys(r.pathNodes) {
			if r.pathNodes[p].within(*target) {
				via = append(via, ReachedViaValuePath+":"+p)
			}
		}
	}
	return via
}

// addRepositories counts a work package's change requests into repos.
func addRepositories(repos map[string]*RepositoryDelivery, wpKey string, crs []ChangeRequest) {
	for _, cr := range crs {
		rd := repos[cr.Repository]
		if rd == nil {
			rd = &RepositoryDelivery{Repository: cr.Repository, WorkPackages: []string{}}
			repos[cr.Repository] = rd
		}
		switch cr.State {
		case ChangeRequestMerged:
			rd.Merged++
		case ChangeRequestOpen:
			rd.Open++
		}
		if len(rd.WorkPackages) == 0 || rd.WorkPackages[len(rd.WorkPackages)-1] != wpKey {
			rd.WorkPackages = append(rd.WorkPackages, wpKey)
		}
	}
}

// resolveKRTarget places a Key Result's target; the node is nil when it names
// no path or one that resolves in no value model.
func resolveKRTarget(t strategyread.KRTarget, models []FitnessModel) (string, *node) {
	if t.ComponentPath == "" {
		return KRTargetNoPath, nil
	}
	n, err := resolveNode(t.ComponentPath, models)
	if err != nil {
		return KRTargetNotInModel, nil
	}
	return KRTargetResolved, &n
}

func deliverKR(t strategyread.KRTarget, models []FitnessModel, defs []deliveryDef, wps []deliveryWP) KRDelivery {
	kd := KRDelivery{
		ID: t.ID, Track: t.Track, Group: t.Group, ObjectiveID: t.ObjectiveID,
		Description: t.Description, ComponentPath: t.ComponentPath,
		Definitions: []string{}, WorkPackages: []WorkPackageDelivery{},
		Repositories: []RepositoryDelivery{}, WithoutChangeRequests: []string{},
	}
	var target *node
	kd.Target, target = resolveKRTarget(t, models)
	serving := map[string]bool{}
	if target != nil {
		serving = servingDefinitions(defs, *target)
	}
	kd.Definitions = append(kd.Definitions, sortedKeys(serving)...)

	repos := map[string]*RepositoryDelivery{}
	for _, r := range wps {
		via := reachedVia(r, t.ID, serving, target)
		if len(via) == 0 {
			continue
		}
		wd := WorkPackageDelivery{Key: r.wp.Key, ID: r.id, ReachedVia: via, ChangeRequests: r.crs}
		wd.Title, _ = r.wp.Payload["title"].(string)
		wd.Status, _ = r.wp.Payload["status"].(string)
		kd.WorkPackages = append(kd.WorkPackages, wd)
		if len(r.crs) == 0 {
			kd.WithoutChangeRequests = append(kd.WithoutChangeRequests, r.wp.Key)
			continue
		}
		addRepositories(repos, r.wp.Key, r.crs)
	}
	for _, name := range sortedRepoKeys(repos) {
		kd.Repositories = append(kd.Repositories, *repos[name])
	}
	return kd
}

// AnalyzeKRDelivery is the analysis itself, free of storage so it can be tested
// on literal data. roadmap is a decoded roadmap_recipe payload.
func AnalyzeKRDelivery(roadmap any, models []FitnessModel, contributors []FitnessContributor, wps []DeliveryWorkPackage) DeliveryReport {
	defs := readDeliveryDefs(models, contributors)
	read := readDeliveryWPs(models, wps)

	var rep DeliveryReport
	for _, t := range strategyread.KeyResultTargets(roadmap) {
		kd := deliverKR(t, models, defs, read)
		if kd.Target != KRTargetResolved {
			rep.KRsWithoutTarget++
		}
		if len(kd.WorkPackages) > 0 {
			rep.KRsWithWorkPackages++
		}
		if len(kd.Repositories) > 0 {
			rep.KRsWithChangeRequests++
		}
		rep.KeyResults = append(rep.KeyResults, kd)
	}
	rep.KRsTotal = len(rep.KeyResults)
	return rep
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedNodeKeys(m map[string]node) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedRepoKeys(m map[string]*RepositoryDelivery) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// KRDelivery runs the analysis on the current artifacts of an instance.
// Archived work packages are left out; a cancelled one is kept, since its
// merged change requests did change the repositories.
func (s *Service) KRDelivery(ctx context.Context, instanceID uuid.UUID) (DeliveryReport, error) {
	in, err := s.loadFitnessInputs(ctx, instanceID)
	if err != nil {
		return DeliveryReport{}, err
	}
	arts, err := s.ListCurrentArtifacts(ctx, instanceID, domain.ArtifactTypeWorkPackage)
	if err != nil {
		return DeliveryReport{}, fmt.Errorf("load work packages: %w", err)
	}
	wps := make([]DeliveryWorkPackage, 0, len(arts))
	for _, a := range arts {
		var p map[string]any
		if err := json.Unmarshal(a.Payload, &p); err != nil {
			return DeliveryReport{}, fmt.Errorf("work package %s: %w", a.ArtifactKey, err)
		}
		wps = append(wps, DeliveryWorkPackage{Key: a.ArtifactKey, Payload: p})
	}
	return AnalyzeKRDelivery(in.roadmap, in.models, in.contributors, wps), nil
}
