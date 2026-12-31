package helm

import (
	"time"
)

// HelmProvision lints the chart, and installs or upgrades the release if that
// finds no error.
func HelmProvision(releaseName, chartPath, namespace string, valuesFiles []string, useAI bool) error {
	if err := HelmLint(chartPath, valuesFiles, useAI); err != nil {
		return err
	}
	exists, err := HelmReleaseExists(releaseName, namespace, false)
	if err != nil {
		return err
	}
	const timeout = 5 * time.Minute
	if exists {
		return HelmUpgrade(releaseName, chartPath, namespace, nil, valuesFiles, nil, false, true, timeout, false, "", "", true, 5, useAI, false, false)
	}
	return HelmInstall(releaseName, chartPath, namespace, valuesFiles, timeout, true, false, nil, nil, "", "", true, useAI)
}
