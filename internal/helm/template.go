package helm

import (
	"fmt"
	"strings"

	"github.com/clouddrove/smurf/internal/ai"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/registry"
)

// HelmTemplate prints the manifests a chart renders to. Only they go to stdout,
// without colour, so the output can be piped to kubectl or saved to a file.
func HelmTemplate(releaseName, chartPath, namespace, repoURL string, valuesFiles []string, useAI bool) error {
	manifest, err := renderTemplate(releaseName, chartPath, namespace, repoURL, valuesFiles)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	_, err = fmt.Println(strings.TrimSpace(manifest))
	return err
}

func renderTemplate(releaseName, chartPath, namespace, repoURL string, valuesFiles []string) (string, error) {
	settings := newSettings()
	actionConfig, err := newActionConfig(settings, namespace, false)
	if err != nil {
		return "", fmt.Errorf("failed to initialize Helm: %w", err)
	}

	client := action.NewInstall(actionConfig)
	client.DryRunStrategy = action.DryRunClient // render only, without a cluster
	client.ReleaseName = releaseName
	client.Namespace = namespace
	client.Replace = true
	client.RepoURL = repoURL
	client.PostRenderer = patchedBy(Kustomize)
	client.PostRenderStrategy = action.PostRenderStrategyNoHooks

	if registry.IsOCI(chartPath) {
		ociClient, err := newOCIClient(settings)
		if err != nil {
			return "", fmt.Errorf("failed to set up the registry client: %w", err)
		}
		client.SetRegistryClient(ociClient)
	}

	located, err := client.LocateChart(chartPath, settings)
	if err != nil {
		return "", fmt.Errorf("failed to locate chart %q: %w", chartPath, err)
	}
	chart, err := loadChartFiles(located)
	if err != nil {
		return "", fmt.Errorf("failed to load chart: %w", err)
	}
	vals, err := loadAndMergeValuesWithSets(valuesFiles, nil, nil, false)
	if err != nil {
		return "", err
	}
	rendered, err := client.Run(chart, vals)
	if err != nil {
		return "", fmt.Errorf("failed to render templates: %w", err)
	}
	rel, err := v1Release(rendered)
	if err != nil {
		return "", err
	}
	manifest := strings.TrimSpace(rel.Manifest)
	for _, hook := range rel.Hooks {
		manifest += fmt.Sprintf("\n---\n# Source: %s\n%s", hook.Path, strings.TrimSpace(hook.Manifest))
	}
	return manifest, nil
}
