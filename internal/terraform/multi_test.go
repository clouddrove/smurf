package terraform

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// roots writes one main.tf per directory below a new working directory.
func roots(t *testing.T, files map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for dir, content := range files {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExpandDirs(t *testing.T) {
	roots(t, map[string]string{"infra/b": "", "infra/a": "", "infra/.terraform": "", "x[1]": ""})
	if err := os.MkdirAll("infra/docs", 0o750); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		in, want []string
		several  bool
	}{
		"one":                   {[]string{"infra/a"}, []string{"infra/a"}, false},
		"one that is missing":   {[]string{"nope"}, []string{"nope"}, false},
		"one with a bracket":    {[]string{"x[1]"}, []string{"x[1]"}, false},
		"glob, only .tf":        {[]string{"infra/*"}, []string{"infra/a", "infra/b"}, true},
		"glob that matches one": {[]string{"infra/a*"}, []string{"infra/a"}, true},
		"order, no duplicates":  {[]string{"infra/b", "./infra/b/", "infra/*"}, []string{"infra/b", "infra/a"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ExpandDirs(tc.in)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, %v, want %v", got, err, tc.want)
			}
			if SeveralDirs(tc.in) != tc.several {
				t.Errorf("SeveralDirs = %v", !tc.several)
			}
		})
	}
	if _, err := ExpandDirs([]string{"infra/d*"}); err == nil {
		t.Error("a glob without a match must fail, or a typo looks like success")
	}
}

func TestDirReports_Aggregate(t *testing.T) {
	same := DirReport{Dir: "same", Status: "ok", Report: &PlanReport{}}
	replaced := DirReport{Dir: "replaced", Status: "ok", Report: &PlanReport{
		HasChanges: true, Summary: PlanSummary{Replace: 1},
		Changes: []PlanChange{{Address: "terraform_data.a", Action: "replace"}},
	}}
	failed := DirReport{Dir: "failed", Status: "error", Error: "boom", err: errors.New("boom")}

	d := DirReports{Directories: []DirReport{same, replaced, failed}}
	if changes, destructions := d.totals(); !changes || !destructions {
		t.Error("a replacement is a change and a destruction")
	}
	if err := d.err(); err == nil || err.Error() != "1 of 3 directories failed: failed" {
		t.Errorf("err = %v", err)
	}
	summary := d.summary("plan")
	for _, want := range []string{
		"## ❌", "| `same` | 0 | 0 | 0 | 0 | no changes |", "| `replaced` | 0 | 0 | 1 | 0 | changes |",
		"| `failed` | ? | ? | ? | ? | failed |", "| replace | `terraform_data.a` |",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary lacks %q:\n%s", want, summary)
		}
	}
	if strings.Contains(summary, "boom") {
		t.Error("error text can hold values and must stay in the log")
	}

	ok := DirReports{Directories: []DirReport{same}}
	if changes, destructions := ok.totals(); changes || destructions || ok.err() != nil {
		t.Error("nothing changed and nothing failed")
	}
}

func TestWithoutValues(t *testing.T) {
	got := withoutValues("Invalid function argument\n\n  on main.tf line 6:\n    ├────\n    │ var.v is \"hunter2\"\n\n" +
		"cannot convert \"hunter2\" to number\n\nError: No value for required variable\n\nUse a -var option.")
	if strings.Contains(got, "hunter2") || !strings.Contains(got, "main.tf line 6") || !strings.Contains(got, "Use a -var option.") {
		t.Errorf("got %q", got)
	}
}

// --var-file=.netrc made Terraform quote the file, and the quote reached the
// JSON report and MCP clients.
func TestWithoutValues_DropsSourceLines(t *testing.T) {
	got := withoutValues("Invalid expression\n\n  on .netrc line 1:\n   1: machine example.com login bob password hunter2\n" +
		"1000: account hunter2\n\nExpected the start of an expression.\n\nError: Next\n\n  on a.tf line 2:\n   2: hunter2")
	want := "Invalid expression\n\n  on .netrc line 1:\n\nExpected the start of an expression.\n\nError: Next\n\n  on a.tf line 2:"
	if got != want {
		t.Errorf("got %q", got)
	}
}

func TestPlanDirs_RejectsBadOptions(t *testing.T) {
	ctx := context.Background()
	if _, _, err := PlanDirs(ctx, []string{"a", "b"}, PlanOptions{Out: "p"}, 4, false, false); err == nil || !strings.Contains(err.Error(), "--out") {
		t.Errorf("--out with several directories: %v", err)
	}
	if _, _, err := PlanDirs(ctx, []string{"a", "b"}, PlanOptions{}, 0, false, false); err == nil {
		t.Error("--parallel 0 would wait forever")
	}
}

// Uses the built-in terraform_data resource, so nothing is downloaded.
func TestPlanDirs_WithTerraform(t *testing.T) {
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("terraform is not installed")
	}
	const v = "variable \"v\" { default = \"hunter2\" }\n"
	roots(t, map[string]string{
		"infra/a": v + "resource \"terraform_data\" \"a\" { input = var.v }",
		"infra/b": v + "output \"n\" { value = tonumber(var.v) }",
		"infra/c": v,
	})
	for _, dir := range []string{"infra/a", "infra/b", "infra/c"} {
		if err := Init(dir, false, false); err != nil {
			t.Fatal(err)
		}
	}
	outputs := filepath.Join(t.TempDir(), "outputs")
	t.Setenv("SMURF_OUTPUT_FILE", outputs)

	reports, hasChanges, err := PlanDirs(context.Background(), []string{"infra/*"}, PlanOptions{}, 2, false, false)
	if err == nil || !hasChanges || len(reports.Directories) != 3 {
		t.Fatalf("reports = %+v, changes = %v, err = %v", reports, hasChanges, err)
	}
	b, jsonErr := json.Marshal(reports)
	if jsonErr != nil {
		t.Fatal(jsonErr)
	}
	if strings.Contains(string(b), "hunter2") {
		t.Errorf("a value reached the JSON: %s", b)
	}
	if !strings.Contains(string(b), `{"dir":"infra/b","status":"error","error":"Invalid function argument`) {
		t.Errorf("unexpected JSON: %s", b)
	}
	if _, err := os.Stat(outputs); err == nil {
		t.Error("no step outputs after a failure, because the answer is unknown")
	}

	if _, _, err := PlanDirs(context.Background(), []string{"infra/a", "infra/c"}, PlanOptions{}, 2, false, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(outputs) // #nosec G304 -- a temporary file of this test
	if err != nil || string(got) != "has_changes=true\nhas_destructions=false\n" {
		t.Errorf("outputs = %q, %v", got, err)
	}
}
