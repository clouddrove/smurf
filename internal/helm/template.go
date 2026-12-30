package helm

import (
	"fmt"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/common"
	commonutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/registry"
)

// HelmTemplate renders the Helm templates for a given chart, values files, and optionally a remote repo.
// HelmTemplate renders the Helm templates for a given chart, values files, and optionally a remote repo.
func HelmTemplate(releaseName, chartPath, namespace, repoURL string, valuesFiles []string, useAI bool) error {
	settings := cli.New()
	actionConfig, err := newActionConfig(settings, namespace, false)
	if err != nil {
		pterm.Error.Printfln("Failed to initialize action configuration: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	client := action.NewInstall(actionConfig)
	client.DryRunStrategy = action.DryRunClient // render only, without a cluster
	client.ReleaseName = releaseName
	client.Namespace = namespace
	client.Replace = true
	client.ChartPathOptions.RepoURL = repoURL // Set repo URL if provided

	if registry.IsOCI(chartPath) {
		ociClient, err := newOCIClient(settings)
		if err != nil {
			return fmt.Errorf("failed to set up the registry client: %w", err)
		}
		client.SetRegistryClient(ociClient)
	}

	spinner, _ := pterm.DefaultSpinner.Start("Locating chart...")

	// ALWAYS use LocateChart to resolve the chart reference
	chartPathFinal, err := client.ChartPathOptions.LocateChart(chartPath, settings)
	if err != nil {
		spinner.Fail(fmt.Sprintf("Failed to locate chart '%s': %v", chartPath, err))
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	spinner.Success(fmt.Sprintf("Chart located: %s", chartPathFinal))

	spinner, _ = pterm.DefaultSpinner.Start("Loading chart...")
	chart, err := loader.Load(chartPathFinal)
	if err != nil {
		spinner.Fail(fmt.Sprintf("Failed to load chart: %v", err))
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	spinner.Success("Chart loaded successfully")

	// Process values files - CORRECTED VERSION
	vals := make(map[string]interface{})
	for _, f := range valuesFiles {
		spinner, _ = pterm.DefaultSpinner.Start(fmt.Sprintf("Reading values file: %s", f))
		additionalVals, err := common.ReadValuesFile(f)
		if err != nil {
			spinner.Fail(fmt.Sprintf("Error reading values file '%s': %v", f, err))
			ai.AIExplainError(useAI, err.Error())
			return err
		}

		// CORRECT: Merge the values maps properly
		// commonutil.CoalesceTables merges two maps[string]interface{}
		vals = commonutil.CoalesceTables(vals, additionalVals)

		spinner.Success(fmt.Sprintf("Values file processed: %s", f))
	}

	spinner, _ = pterm.DefaultSpinner.Start("Rendering Helm templates...")
	rendered, err := client.Run(chart, vals)
	if err != nil {
		spinner.Fail(fmt.Sprintf("Failed to render templates: %v", err))
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	spinner.Success("Templates rendered successfully")

	rel, err := v1Release(rendered)
	if err != nil {
		return err
	}
	pterm.FgGreen.Println(rel.Manifest)
	return nil
}
