package helm

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/kube"
	"helm.sh/helm/v4/pkg/registry"
	helmrelease "helm.sh/helm/v4/pkg/release"
	release "helm.sh/helm/v4/pkg/release/v1"
)

// smurf is built on the Helm 4 SDK and manages releases made by Helm 3 too.
// The choices in this file keep such releases behaving as they did, and keep
// releases made by smurf usable by people who still run the Helm 3 command.

// Server-side apply records who set a field, and refuses a change by anyone
// else. Under the name of its own, smurf could not change a release that the
// helm command made, nor the other way round.
func init() { kube.ManagedFieldsManager = "helm" }

// newSettings reads the Helm environment. KUBECONTEXT picks the cluster too, and
// wins over HELM_KUBECONTEXT. Everything that talks to a cluster starts here, or
// a command could act on one cluster and check another.
func newSettings() *cli.EnvSettings {
	settings := cli.New()
	if kubeContext := os.Getenv("KUBECONTEXT"); kubeContext != "" {
		settings.KubeContext = kubeContext
	}
	return settings
}

// connect gives Helm its cluster and its release storage. Tests replace it.
var connect = func(cfg *action.Configuration, settings *cli.EnvSettings, namespace string) error {
	return cfg.Init(settings.RESTClientGetter(), namespace, os.Getenv("HELM_DRIVER"))
}

// newActionConfig connects Helm to the cluster. Helm's own log is shown only in
// debug mode: Helm 4 would otherwise write it to stderr on every command.
func newActionConfig(settings *cli.EnvSettings, namespace string, debug bool) (*action.Configuration, error) {
	cfg := action.NewConfiguration()
	handler := slog.DiscardHandler
	if debug {
		handler = slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})
	}
	// Objects without a namespace of their own go to this one. Otherwise Helm
	// would put them in the default namespace of the kubeconfig.
	settings.SetNamespace(namespace)
	cfg.SetLogger(handler) // before Init, which hands it to the Kubernetes client
	if err := connect(cfg, settings, namespace); err != nil {
		return nil, err
	}
	return cfg, nil
}

// helmSettings reads the Helm environment (HELM_REPOSITORY_CONFIG and friends),
// or keeps everything under configDir when one is given.
func helmSettings(configDir string) *cli.EnvSettings {
	settings := newSettings()
	if configDir != "" {
		settings.RepositoryConfig = filepath.Join(configDir, "repositories.yaml")
		settings.RepositoryCache = filepath.Join(configDir, "cache")
		settings.RegistryConfig = filepath.Join(configDir, "registry.json")
	}
	return settings
}

// newOCIClient talks to a chart registry with the credentials "helm registry
// login" saved, falling back to Docker's. Helm 4 no longer creates one itself.
func newOCIClient(settings *cli.EnvSettings, opts ...registry.ClientOption) (*registry.Client, error) {
	return registry.NewClient(append([]registry.ClientOption{
		registry.ClientOptWriter(os.Stderr),
		registry.ClientOptCredentialsFile(settings.RegistryConfig),
	}, opts...)...)
}

// waitStrategy keeps the readiness rules of Helm 3. The Helm 4 default watches
// resources, which needs the "watch" permission that a CI account set up for
// Helm 3 may lack. Hooks are waited for in either case.
func waitStrategy(wait bool) kube.WaitStrategy {
	if wait {
		return kube.LegacyStrategy
	}
	return kube.HookOnlyStrategy
}

// serverSideApply answers how to apply an upgrade or rollback. "auto" keeps the
// method the release already uses. A forced replacement cannot be combined with
// server-side apply, so Helm would refuse it.
func serverSideApply(force bool) string {
	if force {
		return "false"
	}
	return "auto"
}

// v1Release unwraps the version-neutral release that Helm 4 actions return.
func v1Release(r helmrelease.Releaser) (*release.Release, error) {
	switch rel := r.(type) {
	case *release.Release:
		return rel, nil
	case release.Release:
		return &rel, nil
	default:
		return nil, fmt.Errorf("unsupported release format %T", r)
	}
}

func v1Releases(rs []helmrelease.Releaser) ([]*release.Release, error) {
	out := make([]*release.Release, 0, len(rs))
	for _, r := range rs {
		rel, err := v1Release(r)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, nil
}
