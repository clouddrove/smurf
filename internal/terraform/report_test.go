package terraform

import (
	"encoding/json"
	"strings"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
)

func change(address string, actions ...tfjson.Action) *tfjson.ResourceChange {
	return &tfjson.ResourceChange{
		Address: address, Type: "aws_db_instance",
		Change: &tfjson.Change{Actions: actions, After: map[string]any{"password": "hunter2"}},
	}
}

// Terraform lists unchanged resources as no-op. Counting them made stf drift
// report drift on infrastructure that matched its configuration.
func TestNewPlanReport_UnchangedInfrastructureHasNoChanges(t *testing.T) {
	r := newPlanReport(&tfjson.Plan{ResourceChanges: []*tfjson.ResourceChange{
		change("aws_db_instance.a", tfjson.ActionNoop),
		change("data.aws_ami.b", tfjson.ActionRead),
	}}, false)

	if r.HasChanges || len(r.Changes) != 0 || r.Summary != (PlanSummary{}) {
		t.Errorf("unchanged plan reported as changed: %+v", r)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"changes":[]`) {
		t.Errorf("empty changes should be [] rather than null: %s", b)
	}
}

func TestNewPlanReport_ClassifiesActions(t *testing.T) {
	moved := change("aws_db_instance.new", tfjson.ActionNoop)
	moved.PreviousAddress = "aws_db_instance.old"
	imported := change("aws_db_instance.imported", tfjson.ActionNoop)
	imported.Change.Importing = &tfjson.Importing{ID: "db-1"}

	r := newPlanReport(&tfjson.Plan{
		ResourceChanges: []*tfjson.ResourceChange{
			change("c", tfjson.ActionCreate),
			change("u", tfjson.ActionUpdate),
			change("d", tfjson.ActionDelete),
			change("r1", tfjson.ActionDelete, tfjson.ActionCreate),
			change("r2", tfjson.ActionCreate, tfjson.ActionDelete),
			moved, imported,
		},
		OutputChanges: map[string]*tfjson.Change{
			"same": {Actions: tfjson.Actions{tfjson.ActionNoop}},
			"url":  {Actions: tfjson.Actions{tfjson.ActionUpdate}},
		},
	}, true)

	if want := (PlanSummary{Create: 1, Update: 1, Replace: 2, Delete: 1, Other: 2}); r.Summary != want {
		t.Errorf("summary = %+v, want %+v", r.Summary, want)
	}
	if len(r.OutputChanges) != 1 || r.OutputChanges[0].Name != "url" {
		t.Errorf("output changes = %+v", r.OutputChanges)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "hunter2") {
		t.Error("attribute values must not appear in the report")
	}
}
