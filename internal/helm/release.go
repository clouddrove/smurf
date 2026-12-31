package helm

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	release "helm.sh/helm/v4/pkg/release/v1"
)

// debugf prints only with --debug.
func debugf(debug bool, format string, args ...any) {
	if debug {
		pterm.Printf(format, args...)
	}
}

// settingNames leaves the values out of --set arguments, as they are often
// passwords and logs are read by many. A value with a comma arrives in pieces,
// so a piece without a name is left out too.
func settingNames(settings []string) string {
	var names []string
	for _, setting := range settings {
		if name, _, ok := strings.Cut(setting, "="); ok {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// HelmReleaseExists says whether the namespace has a release with this name, in
// any status.
func HelmReleaseExists(releaseName, namespace string, debug bool) (bool, error) {
	actionConfig, err := initActionConfig(namespace, debug)
	if err != nil {
		return false, err
	}
	return releaseExists(actionConfig, releaseName, namespace, debug)
}

func releaseExists(actionConfig *action.Configuration, releaseName, namespace string, debug bool) (bool, error) {
	list := action.NewList(actionConfig)
	list.All = true
	list.SetStateMask()
	found, err := list.Run()
	if err != nil {
		return false, fmt.Errorf("failed to list releases: %w", err)
	}
	releases, err := v1Releases(found)
	if err != nil {
		return false, err
	}
	for _, r := range releases {
		debugf(debug, "Found release %s in namespace %s (status: %s, revision: %d)\n", r.Name, r.Namespace, r.Info.Status, r.Version)
	}
	return slices.ContainsFunc(releases, func(r *release.Release) bool {
		return r.Name == releaseName && r.Namespace == namespace
	}), nil
}
