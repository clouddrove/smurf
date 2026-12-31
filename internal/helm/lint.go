package helm

import (
	"errors"
	"fmt"
	"os"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/v2/lint/support"
)

// HelmLint runs Helm's built-in linting on a specified chart directory or tarball,
// optionally merging values from given YAML files and parsing additional values,
// passed through the --set mechanism. Upon completion, it displays any detected
// linting messages and returns an error if the chart has any problem of severity ERROR.
func HelmLint(chartPath string, fileValues []string, useAI bool) error {
	client := action.NewLint()

	vals, err := loadAndMergeValuesWithSets(fileValues, nil, nil, false)
	if err != nil {
		pterm.Error.Printfln("%v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	result := client.Run([]string{chartPath}, vals)
	out := os.Stdout
	if len(result.Errors) > 0 {
		out = os.Stderr // where the error goes, so that a CI log keeps the order
	}
	for _, msg := range result.Messages {
		switch msg.Severity {
		case support.ErrorSev: // part of the returned error
		case support.WarningSev:
			pterm.Fprintln(out, pterm.Yellow(msg))
		default:
			pterm.Fprintln(out, msg)
		}
	}
	// Errors also holds failures that have no message, such as a missing chart.
	if len(result.Errors) > 0 {
		err := fmt.Errorf("chart %s failed linting: %w", chartPath, errors.Join(result.Errors...))
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	pterm.Success.Println("Linting completed successfully")
	return nil
}
