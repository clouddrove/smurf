package terraform

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// Runs every command against the real Terraform. The resource is built in, so
// nothing is downloaded and nothing exists outside the directory.
func TestLifecycle(t *testing.T) {
	needTerraform(t)
	dir := t.TempDir()
	config := filepath.Join(dir, "main.tf")
	writeFile(t, config, `variable "name" {}
variable "password" {
  default   = "hunter2secret"
  sensitive = true
}
resource "terraform_data" "a" {
  input = var.name
}
output "name" {
  value = terraform_data.a.output
}
output "password" {
  value     = var.password
  sensitive = true
}
`)
	vars := []string{"name=web"}

	// run fails the test on an error, and on a secret in the output.
	run := func(name string, fn func() error, want ...string) string {
		t.Helper()
		out, err := stdoutOf(t, fn)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		if strings.Contains(out, "hunter2secret") {
			t.Errorf("%s shows a sensitive value:\n%s", name, out)
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%s lacks %q:\n%s", name, w, out)
			}
		}
		return out
	}
	plan := func(out string, wantChanges bool) func() error {
		return func() error {
			changes, err := Plan(vars, nil, dir, false, nil, true, "", out, false)
			if err == nil && changes != wantChanges {
				t.Errorf("Plan reports changes = %t, want %t", changes, wantChanges)
			}
			return err
		}
	}

	run("init", func() error { return Init(dir, false, false) }, "Terraform is initialized")
	run("validate", func() error { return Validate(dir, false) })
	run("plan", plan("", true), "1 to add")
	run("plan --out", plan("p.out", true), "smurf stf apply p.out")
	run("show plan", func() error { return ShowPlan("p.out", nil, nil, dir, false, false) }, "terraform_data.a")
	run("apply plan", func() error { return ApplyWithPlan("p.out", nil, nil, true, dir, nil, "", false) }, "1 added")
	run("plan again", plan("", false), "No changes")
	run("apply again", func() error { return Apply(true, vars, nil, true, dir, nil, "", false) }, "No changes to apply")
	run("output", func() error { return Output(dir, "table", vars, nil, false) }, "name: web", "password: "+sensitiveHidden)
	run("show", func() error { return ShowState(nil, nil, dir, false, false) }, "terraform_data.a", sensitiveHidden)
	run("show resource", func() error { return ShowResource("terraform_data.a", nil, nil, dir, false, false) }, "web")
	run("state-list", func() error { return StateList(dir, "table", false) }, "terraform_data.a")
	run("refresh", func() error { return Refresh(vars, nil, true, dir, false) })
	run("drift", func() error {
		_, err := DetectDrift(context.Background(), PlanOptions{Dir: dir, Vars: vars}, false)
		return err
	}, "No drift")
	for name, fn := range map[string]func() error{
		"show resource --json": func() error { return ShowResource("terraform_data.a", nil, nil, dir, true, false) },
		"state-list -o json":   func() error { return StateList(dir, "json", false) },
	} {
		if out := run(name, fn); !json.Valid([]byte(out)) {
			t.Errorf("%s does not print JSON:\n%s", name, out)
		}
	}
	if _, err := stdoutOf(t, func() error { return ShowResource("terraform_data.nope", nil, nil, dir, false, false) }); err == nil {
		t.Error("show of an unknown resource succeeds")
	}

	vars = []string{"name=api"}
	run("apply a change", func() error { return Apply(true, vars, nil, true, dir, nil, "", false) }, "1 changed")
	run("state-push", func() error { return StatePush(dir, true, true, true, "0s", false) }, "backed up", "Successfully pushed")
	run("destroy", func() error { return Destroy(true, true, dir, vars, nil, false) }, "destroyed: 1")
	run("import", func() error { return Import("terraform_data.a", "x", dir, vars, nil, nil, true, "", "", false) })
	run("state-list after import", func() error { return StateList(dir, "table", false) }, "terraform_data.a")

	writeFile(t, config, `resource "terraform_data" "a" { input = var.nope }`)
	if _, err := stdoutOf(t, func() error { return Validate(dir, false) }); err == nil {
		t.Error("validate accepts an unknown variable")
	}
	if _, err := stdoutOf(t, func() error { return Apply(true, nil, nil, true, dir, nil, "", false) }); err == nil {
		t.Error("apply accepts a broken configuration")
	}
}
