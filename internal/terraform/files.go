package terraform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/ci"
)

// resolveFile finds a file the user named. Terraform runs inside dir and reads
// relative names from there, while people often name them from where they stand.
// Both work, dir first, because "plan --out" writes there.
func resolveFile(kind, dir, name string) (string, error) {
	candidates := []string{name}
	if !filepath.IsAbs(name) {
		candidates = []string{filepath.Join(dir, name), name}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return filepath.Abs(c)
		}
	}
	return "", fmt.Errorf("%s not found: %s", kind, name)
}

func resolveVarFiles(dir string, names []string) ([]string, error) {
	out := make([]string, 0, len(names))
	for _, name := range names {
		path, err := resolveFile("variable file", dir, name)
		if err != nil {
			return nil, err
		}
		out = append(out, path)
	}
	return out, nil
}

// variableName leaves the value out of the log. It can be a secret that
// smurf.yaml took from the environment.
func variableName(assignment string) string {
	name, _, _ := strings.Cut(assignment, "=")
	return name
}

// showTarget says what is about to change, right above the question whether to
// go ahead.
func showTarget(dir string) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	environment := configs.EnvironmentName()
	if environment == "" {
		environment = "none"
	}
	Info("Environment: %s", environment)
	Info("Directory: %s", dir)
}

// privatePlanFile names a plan file in a directory only this user can read. A
// plan holds secrets in clear text, so call remove as soon as it is applied.
func privatePlanFile() (path string, remove func(), err error) {
	dir, err := os.MkdirTemp("", "smurf-plan-")
	if err != nil {
		return "", nil, fmt.Errorf("failed to create plan directory: %w", err)
	}
	return filepath.Join(dir, "tfplan"), func() { _ = os.RemoveAll(dir) }, nil
}

// commandError shows what Terraform said without the exit status in front.
type commandError struct{ err error }

var exitStatus = regexp.MustCompile(`^exit status \d+\s+`)

func (e commandError) Error() string {
	text := strings.TrimSpace(exitStatus.ReplaceAllString(e.err.Error(), ""))
	return strings.TrimPrefix(text, "Error: ")
}

func (e commandError) Unwrap() error { return e.err }

func tidyError(err error) error {
	var done commandError
	if err == nil || errors.As(err, &done) {
		return err
	}
	return commandError{err}
}

// PublishPlan adds a plan to the CI job summary, so a reviewer sees what would
// change without opening the log, and tells later steps whether anything would
// change or be destroyed. It does nothing outside CI.
func PublishPlan(dir string, report *PlanReport) {
	if ci.SummaryEnabled() {
		ci.Summary(planSummary(dir, report))
	}
	publishPlanOutputs(report.HasChanges, report.destroys())
}

func publishPlanOutputs(hasChanges, hasDestructions bool) {
	ci.Output("has_changes", strconv.FormatBool(hasChanges))
	ci.Output("has_destructions", strconv.FormatBool(hasDestructions))
}

// planSummary never contains attribute values, because they can be secrets.
func planSummary(dir string, r *PlanReport) string {
	if dir == "" {
		dir = "."
	}
	if !r.HasChanges {
		return fmt.Sprintf("## ✅ Terraform plan: no changes\n\n**Directory:** `%s`\n", dir)
	}
	icon := "📝"
	if r.destroys() {
		icon = "⚠️"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s Terraform plan: %d to create, %d to update, %d to replace, %d to delete\n\n**Directory:** `%s`\n\n",
		icon, r.Summary.Create, r.Summary.Update, r.Summary.Replace, r.Summary.Delete, dir)
	b.WriteString(changesTable(r))
	return b.String()
}

// changesTable lists what would change, without attribute values.
func changesTable(r *PlanReport) string {
	var b strings.Builder
	const maxRows = 100
	var rows [][]string
	// What destroys something comes first, so a long plan cannot hide it.
	for _, destructive := range []bool{true, false} {
		for _, c := range r.Changes {
			if (c.Action == "delete" || c.Action == "replace") == destructive {
				rows = append(rows, []string{c.Action, "`" + c.Address + "`"})
			}
		}
	}
	for _, o := range r.OutputChanges {
		rows = append(rows, []string{o.Action, "`output." + o.Name + "`"})
	}
	left := 0
	if len(rows) > maxRows {
		left, rows = len(rows)-maxRows, rows[:maxRows]
	}
	b.WriteString(ci.Table([]string{"Action", "Resource"}, rows))
	if left > 0 {
		fmt.Fprintf(&b, "\n%d more changes are in the log.\n", left)
	}
	return b.String()
}
