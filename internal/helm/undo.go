package helm

import (
	"fmt"
	"time"

	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/release/common"
	release "helm.sh/helm/v4/pkg/release/v1"
)

// undo takes back a release whose pods turned out to be unhealthy, for --atomic.
// Helm only does so while it waits, and a container without a readiness probe
// counts as ready until it crashes. It returns cause, and what came of it.
func undo(cfg *action.Configuration, broken *release.Release, timeout time.Duration, cause error) error {
	name := broken.Name
	if err := markFailed(cfg, broken, cause); err != nil {
		return fmt.Errorf("%w. The rollback failed too: %w", cause, err)
	}
	good, err := lastGood(cfg, broken)
	if err != nil {
		return fmt.Errorf("%w. The rollback failed too: %w", cause, err)
	}
	if good == 0 {
		client := action.NewUninstall(cfg)
		client.DisableHooks = true
		client.Timeout = timeout
		client.WaitStrategy = waitStrategy(false)
		if _, err := client.Run(name); err != nil {
			return fmt.Errorf("%w. Removing the release failed too: %w", cause, err)
		}
		pterm.Warning.Printfln("Removed %s again, because of --atomic.", name)
		return fmt.Errorf("%w. The release was removed again", cause)
	}

	client := action.NewRollback(cfg)
	client.Version = good
	client.Timeout = timeout
	client.WaitStrategy = waitStrategy(true)
	client.ServerSideApply = serverSideApply(false)
	if err := client.Run(name); err != nil {
		return fmt.Errorf("%w. The rollback to revision %d failed too: %w", cause, good, err)
	}
	pterm.Warning.Printfln("Rolled %s back to revision %d, because of --atomic.", name, good)
	return fmt.Errorf("%w. Rolled back to revision %d", cause, good)
}

// undoIf is undo when atomic is set, and otherwise returns cause.
func undoIf(atomic bool, cfg *action.Configuration, broken *release.Release, timeout time.Duration, cause error) error {
	if !atomic {
		return cause
	}
	return undo(cfg, broken, timeout, cause)
}

// markFailed corrects the history, so that nobody rolls back to this revision.
func markFailed(cfg *action.Configuration, broken *release.Release, cause error) error {
	broken.SetStatus(common.StatusFailed, fmt.Sprintf("Release %q failed: %v", broken.Name, cause))
	return cfg.Releases.Update(broken)
}

// lastGood returns the last revision before broken that worked, or 0.
func lastGood(cfg *action.Configuration, broken *release.Release) (int, error) {
	history, err := cfg.Releases.History(broken.Name)
	if err != nil {
		return 0, err
	}
	good := 0
	for _, r := range history {
		rel, err := v1Release(r)
		if err != nil {
			return 0, err
		}
		worked := rel.Info.Status == common.StatusSuperseded || rel.Info.Status == common.StatusDeployed
		if worked && rel.Version < broken.Version && rel.Version > good {
			good = rel.Version
		}
	}
	return good, nil
}
