package helm

import (
	"errors"
	"fmt"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
)

// HelmLint runs Helm's built-in linting on a specified chart directory or tarball,
// optionally merging values from given YAML files and parsing additional values,
// passed through the --set mechanism. Upon completion, it displays any detected
// linting messages and returns an error if the chart has any problem of severity ERROR.
func HelmLint(chartPath string, fileValues []string, useAI bool) error {
	spinner, _ := pterm.DefaultSpinner.Start("Linting chart")
	defer spinner.Stop()

	client := action.NewLint()

	vals, err := loadAndMergeValuesWithSets(fileValues, nil, nil, false)
	if err != nil {
		pterm.Error.Printfln("%v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	result := client.Run([]string{chartPath}, vals)
	for _, msg := range result.Messages {
		pterm.FgYellow.Println(msg)
	}
	// Errors also holds failures that have no message, such as a missing chart.
	if len(result.Errors) > 0 {
		err := fmt.Errorf("chart %s failed linting: %w", chartPath, errors.Join(result.Errors...))
		spinner.Fail("Linting failed")
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	spinner.Success("Linting completed successfully")
	return nil
}
