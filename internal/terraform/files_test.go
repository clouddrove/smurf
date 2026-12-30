package terraform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("infra", 0o750); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"infra/both", "both", "infra/inside", "outside"} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{
		"inside": "infra/inside", "outside": "outside", "both": "infra/both", "infra/inside": "infra/inside",
	} {
		got, err := resolveFile("file", "infra", name)
		if err != nil {
			t.Fatal(err)
		}
		if abs, _ := filepath.Abs(want); got != abs {
			t.Errorf("%s: got %s, want %s", name, got, abs)
		}
	}
	if _, err := resolveFile("plan file", "infra", "nope"); err == nil || err.Error() != "plan file not found: nope" {
		t.Errorf("err = %v", err)
	}
}

func TestTidyError(t *testing.T) {
	cause := errors.New("exit status 1\n\nError: Reference to undeclared input variable\n\n  on main.tf line 2\n")
	err := tidyError(cause)
	if want := "Reference to undeclared input variable\n\n  on main.tf line 2"; err.Error() != want {
		t.Errorf("got %q, want %q", err, want)
	}
	if !errors.Is(err, cause) || tidyError(nil) != nil {
		t.Error("the cause must stay reachable, and nil must stay nil")
	}
}

func TestPlanSummary_DestructiveChangesComeFirst(t *testing.T) {
	r := &PlanReport{HasChanges: true, Summary: PlanSummary{Create: 1, Delete: 1}, Changes: []PlanChange{
		{Address: "aws_s3_bucket.new", Action: "create"}, {Address: "aws_db_instance.main", Action: "delete"},
	}}
	got := planSummary("infra", r)
	if !strings.Contains(got, "⚠️") || strings.Index(got, "aws_db_instance.main") > strings.Index(got, "aws_s3_bucket.new") {
		t.Errorf("a deletion must stand out:\n%s", got)
	}
}
