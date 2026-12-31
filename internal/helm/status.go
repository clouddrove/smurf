package helm

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
)

// HelmStatus retrieves and displays the status of a specified Helm release within a given namespace.
// It initializes the Helm action configuration, fetches the release status, and presents it in a formatted table.
// Additionally, it checks the readiness of the associated Kubernetes resources and provides detailed feedback.
//
// format selects the output shape: "table" (default) renders the existing
// human-facing table, spinner, notes and readiness report; "json"/"yaml"
// print a single machine-readable document to stdout and suppress every
// other stdout write (spinner, tables, notes, AI explanations) so pipelines
// consuming stdout only ever see that document. Errors are still returned
// normally and land on stderr via the caller.
func HelmStatus(releaseName, namespace, format string, useAI bool) error {
	isTable := format == "" || format == "table"

	if !isTable {
		// Shared helpers reached below (getKubeClient, resourcesReady) print
		// via pterm unconditionally; redirect pterm's default writer to
		// stderr for the duration of the call so none of that can land
		// inside the JSON/YAML document on stdout, and restore it on return.
		pterm.SetDefaultOutput(os.Stderr)
		defer pterm.SetDefaultOutput(os.Stdout)
	}

	actionConfig, err := newActionConfig(settings, namespace, false)
	if err != nil {
		if isTable {
			logDetailedError("helm status", err, namespace, releaseName)
			ai.AIExplainError(useAI, err.Error())
		}
		return err
	}

	statusAction := action.NewStatus(actionConfig)
	found, err := statusAction.Run(releaseName)
	if err != nil {
		if isTable {
			logDetailedError("helm status", err, namespace, releaseName)
			ai.AIExplainError(useAI, err.Error())
		}
		return err
	}

	rel, err := v1Release(found)
	if err != nil {
		return err
	}

	client, err := getKubeClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	waiting, err := notReady(ctx, client, rel)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	if !isTable {
		result := map[string]interface{}{
			"name":                rel.Name,
			"namespace":           rel.Namespace,
			"status":              rel.Info.Status.String(),
			"revision":            rel.Version,
			"notes":               rel.Info.Notes,
			"all_resources_ready": len(waiting) == 0,
			"not_ready_resources": waiting,
		}
		if format == "yaml" {
			return printYAML(result)
		}
		return printJSON(result)
	}

	printRelease(client, rel)
	if rel.Info.Notes != "" {
		fmt.Printf("\n%s\n%s\n", pterm.Bold.Sprint("NOTES"), strings.TrimSpace(rel.Info.Notes))
	}
	if len(waiting) == 0 {
		fmt.Printf("\n✅ %s is ready\n", rel.Name)
		return nil
	}
	printUnreadyPods(rel.Namespace, rel.Name, nil)
	fmt.Printf("⚠️  %s is not ready: %s\n", rel.Name, strings.Join(waiting, ", "))
	return nil
}
