package helm

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"helm.sh/helm/v4/pkg/action"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	helmrelease "helm.sh/helm/v4/pkg/release"
	"helm.sh/helm/v4/pkg/storage/driver"
)

// upgradeInTurn upgrades a release after any other deploy of it, as when two
// pipelines run at once. Helm refuses that, before it changes the cluster.
func upgradeInTurn(cfg *action.Configuration, client *action.Upgrade, name string, ch *chart.Chart, vals map[string]any) (helmrelease.Releaser, error) {
	deadline := time.Now().Add(client.Timeout)
	for {
		if err := waitForTurn(cfg, name, client.Namespace, client.Timeout); err != nil {
			return nil, err
		}
		upgraded, err := client.Run(name, ch, vals)
		if err == nil || !startedByOther(err) || time.Now().After(deadline) {
			return upgraded, err
		}
	}
}

// startedByOther recognizes the two ways in which Helm says that another
// upgrade was a moment faster. It does not export the first error.
func startedByOther(err error) bool {
	return errors.Is(err, driver.ErrReleaseExists) || strings.Contains(err.Error(), "another operation (install/upgrade/rollback) is in progress")
}

// waitForTurn waits while another deploy works on the release. One that was
// killed leaves the release like that for good, so a deploy that started longer
// ago than the timeout is not waited for.
func waitForTurn(cfg *action.Configuration, name, namespace string, timeout time.Duration) error {
	for told := false; ; told = true {
		last, err := cfg.Releases.Last(name)
		if err != nil {
			return nil // Helm reports it better
		}
		rel, err := v1Release(last)
		if err != nil || !rel.Info.Status.IsPending() {
			return err
		}
		if time.Since(rel.Info.LastDeployed) > timeout {
			return fmt.Errorf("another deploy of %s started at %s and has not finished. If it was stopped, repair the release with: %s",
				name, rel.Info.LastDeployed.Format(time.DateTime), repairCommand(cfg, name, namespace))
		}
		if !told {
			fmt.Printf("⏳ Another deploy of %s is running (revision %d). Waiting for it...\n", name, rel.Version)
		}
		time.Sleep(readinessPollInterval)
	}
}

func repairCommand(cfg *action.Configuration, name, namespace string) string {
	if deployed, err := cfg.Releases.Deployed(name); err == nil {
		if good, err := v1Release(deployed); err == nil {
			return fmt.Sprintf("smurf selm rollback %s %d -n %s", name, good.Version, namespace)
		}
	}
	return fmt.Sprintf("smurf selm uninstall %s -n %s", name, namespace)
}
