package terraform

import (
	"context"
	"fmt"

	"github.com/clouddrove/smurf/internal/ai"
)

// DetectDrift refreshes state against the real infrastructure and lists every
// resource that no longer matches the configuration.
func DetectDrift(ctx context.Context, opts PlanOptions, useAI bool) (bool, error) {
	Info("Starting Terraform drift detection...")

	report, err := PlanChanges(ctx, opts)
	if err != nil {
		Error("Failed to check for drift.")
		ai.AIExplainError(useAI, err.Error())
		return false, err
	}

	printDrift(report)
	PublishDrift(opts.Dir, report)
	return report.HasChanges, nil
}

// PublishDrift adds the drift of one directory to the CI summary and outputs.
func PublishDrift(dir string, report *PlanReport) {
	(&DirReports{Directories: []DirReport{{Dir: dir, Report: report}}}).publishSummary("drift")
	publishPlanOutputs(report.HasChanges, report.destroys())
}

func printDrift(report *PlanReport) {
	if !report.HasChanges {
		Success("No drift detected. Your infrastructure is in sync.")
		return
	}

	Warn("Drift detected in your infrastructure:")
	for _, c := range report.Changes {
		fmt.Printf("  - %s: %s\n", c.Address, c.Action)
	}
	for _, o := range report.OutputChanges {
		fmt.Printf("  - output.%s: %s\n", o.Name, o.Action)
	}
	Warn("Run 'smurf stf apply' to reconcile.")
}
