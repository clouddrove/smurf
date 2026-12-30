package terraform

import (
	"context"
	"fmt"

	"github.com/clouddrove/smurf/internal/ai"
)

// DetectDrift refreshes state against the real infrastructure and lists every
// resource that no longer matches the configuration.
func DetectDrift(opts PlanOptions, useAI bool) error {
	Info("Starting Terraform drift detection...")

	report, err := PlanChanges(context.Background(), opts)
	if err != nil {
		Error("Failed to check for drift.")
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	printDrift(report)
	return nil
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
