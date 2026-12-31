package helm

import (
	"fmt"
	"sync"
	"time"

	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
)

// HelmProvision orchestrates a "provisioning" workflow that checks whether a specified Helm release
// already exists in the cluster and chooses either to install or upgrade. In parallel, it also runs
// linting and template rendering for the chart. If any step fails, a consolidated error is returned.
// Otherwise, a success message is printed.
func HelmProvision(releaseName, chartPath, namespace string, valuesFiles []string, useAI bool) error {
	actionConfig, err := newActionConfig(settings, namespace, false)
	if err != nil {
		pterm.Error.Printfln("Failed to initialize Helm action configuration: %v \n", err)
		return err
	}

	// Check if release exists
	exists, err := checkReleaseExists(actionConfig, releaseName)
	if err != nil {
		return err
	}

	// Run lint and template in parallel
	var wg sync.WaitGroup
	var lintErr, templateErr error

	wg.Add(2)
	go func() {
		defer wg.Done()
		lintErr = HelmLint(chartPath, valuesFiles, useAI)
	}()
	go func() {
		defer wg.Done()
		templateErr = HelmTemplate(releaseName, chartPath, namespace, "", valuesFiles, useAI)
	}()

	// Perform install/upgrade after lint/template
	var operationErr error
	if exists {
		pterm.Info.Printfln("Release %s exists, performing upgrade...", releaseName)

		operationErr = HelmUpgrade(
			releaseName,
			chartPath,
			namespace,
			nil, // setValues
			valuesFiles,
			nil,           // setLiteral
			false,         // createNamespace
			true,          // atomic
			5*time.Minute, // timeout
			false,         // debug
			"",            // repoURL
			"",            // version
			true,
			5,
			useAI,
			false,
			false, // verify readiness
		)
	} else {
		pterm.Info.Printfln("Release %s does not exist, performing install...", releaseName)
		operationErr = HelmInstall(
			releaseName,
			chartPath,
			namespace,
			valuesFiles,
			5*time.Minute,
			true,  // atomic
			false, // debug
			[]string{},
			[]string{},
			"",
			"",
			true,
			useAI,
		)
	}
	wg.Wait()

	// Check all errors
	if operationErr != nil {
		pterm.Error.Printfln("Operation failed: %v \n", operationErr)
		return operationErr
	}
	if lintErr != nil {
		pterm.Warning.Printfln("Lint warnings: %v \n", lintErr)
	}
	if templateErr != nil {
		pterm.Warning.Printfln("Template warnings: %v \n", templateErr)
	}

	pterm.Success.Printfln("Provisioning completed successfully for %s in namespace %s", releaseName, namespace)
	return nil
}

func checkReleaseExists(actionConfig *action.Configuration, releaseName string) (bool, error) {
	client := action.NewList(actionConfig)
	client.All = true // Check all namespaces
	found, err := client.Run()
	if err != nil {
		return false, fmt.Errorf("failed to list releases: %v", err)
	}

	results, err := v1Releases(found)
	if err != nil {
		return false, err
	}
	for _, result := range results {
		if result.Name == releaseName {
			return true, nil
		}
	}
	return false, nil
}
