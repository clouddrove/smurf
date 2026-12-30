package terraform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/hashicorp/terraform-exec/tfexec"
	tfjson "github.com/hashicorp/terraform-json"
)

// PlanOptions selects what PlanChanges plans.
type PlanOptions struct {
	Vars, VarFiles, Targets []string
	Dir, State, Out         string
	Destroy, NoRefresh      bool
}

// PlanReport describes a plan without any attribute values. Values can hold
// secrets, and the report is meant to be logged and handed to AI agents.
type PlanReport struct {
	HasChanges    bool           `json:"has_changes"`
	Summary       PlanSummary    `json:"summary"`
	Changes       []PlanChange   `json:"changes"`
	OutputChanges []OutputChange `json:"output_changes"`
	PlanFile      string         `json:"plan_file,omitempty"`
}

// PlanSummary counts changes by action. A replacement counts once, under
// Replace, rather than as one add and one destroy.
type PlanSummary struct {
	Create  int `json:"create"`
	Update  int `json:"update"`
	Replace int `json:"replace"`
	Delete  int `json:"delete"`
	Other   int `json:"other"`
}

// PlanChange is one resource Terraform would act on.
type PlanChange struct {
	Address string `json:"address"`
	Type    string `json:"type"`
	Action  string `json:"action"`
	Reason  string `json:"reason,omitempty"`
}

// OutputChange is one root output whose value would change.
type OutputChange struct {
	Name   string `json:"name"`
	Action string `json:"action"`
}

// PlanChanges runs terraform plan and reports what would change.
func PlanChanges(opts PlanOptions) (*PlanReport, error) {
	tf, err := GetTerraform(opts.Dir)
	if err != nil {
		return nil, err
	}

	planOptions, err := buildPlanOptions(opts.Vars, opts.VarFiles, opts.Targets, opts.State)
	if err != nil {
		return nil, err
	}

	planFile := opts.Out
	if planFile == "" {
		// A plan file holds secrets in clear text, so it goes in a private
		// directory and does not outlive the call.
		tmp, err := os.MkdirTemp("", "smurf-plan-")
		if err != nil {
			return nil, fmt.Errorf("failed to create plan directory: %w", err)
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		planFile = filepath.Join(tmp, "tfplan")
	}
	planOptions = append(planOptions,
		tfexec.Out(planFile), tfexec.Destroy(opts.Destroy), tfexec.Refresh(!opts.NoRefresh))

	hasChanges, err := tf.Plan(context.Background(), planOptions...)
	if err != nil {
		return nil, err
	}
	plan, err := tf.ShowPlanFile(context.Background(), planFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read plan: %w", err)
	}

	report := newPlanReport(plan, hasChanges)
	report.PlanFile = opts.Out
	return report, nil
}

// newPlanReport keeps only entries Terraform would act on. resource_changes
// lists every resource in the configuration, with unchanged ones as "no-op",
// so its length says nothing about whether anything changed.
func newPlanReport(plan *tfjson.Plan, hasChanges bool) *PlanReport {
	r := &PlanReport{HasChanges: hasChanges, Changes: []PlanChange{}, OutputChanges: []OutputChange{}}
	for _, rc := range plan.ResourceChanges {
		action := changeAction(rc)
		switch action {
		case "":
			continue
		case "create":
			r.Summary.Create++
		case "update":
			r.Summary.Update++
		case "replace":
			r.Summary.Replace++
		case "delete":
			r.Summary.Delete++
		default:
			r.Summary.Other++
		}
		r.Changes = append(r.Changes, PlanChange{
			Address: rc.Address, Type: rc.Type, Action: action, Reason: string(rc.ActionReason),
		})
	}
	for name, change := range plan.OutputChanges {
		if action := actionName(change.Actions); action != "" {
			r.OutputChanges = append(r.OutputChanges, OutputChange{Name: name, Action: action})
		}
	}
	sort.Slice(r.OutputChanges, func(i, j int) bool { return r.OutputChanges[i].Name < r.OutputChanges[j].Name })
	return r
}

// changeAction names what happens to a resource, or "" for nothing. Imports
// and moves change only the state, so Terraform reports their action as no-op.
func changeAction(rc *tfjson.ResourceChange) string {
	if rc.Change == nil {
		return ""
	}
	if action := actionName(rc.Change.Actions); action != "" {
		return action
	}
	switch {
	case rc.Change.Importing != nil:
		return "import"
	case rc.PreviousAddress != "" && rc.PreviousAddress != rc.Address:
		return "move"
	}
	return ""
}

// actionName returns "" for no-op and for data source reads, neither of which
// changes infrastructure.
func actionName(a tfjson.Actions) string {
	switch {
	case a.NoOp(), a.Read(), len(a) == 0:
		return ""
	case a.Replace():
		return "replace"
	case a.Create():
		return "create"
	case a.Update():
		return "update"
	case a.Delete():
		return "delete"
	default:
		// Newer actions such as forget pass through rather than vanish.
		return string(a[0])
	}
}
