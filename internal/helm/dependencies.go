package helm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/downloader"
	"helm.sh/helm/v4/pkg/getter"
	"helm.sh/helm/v4/pkg/registry"
	"helm.sh/helm/v4/pkg/repo/v1"
)

// ReadOnly is set where nothing may be written, as in the MCP server. A chart
// whose dependencies are missing is an error then.
var ReadOnly bool

// downloadDependencies fills the charts directory of a chart, in the versions
// from Chart.lock if there is one, as "helm dependency build" does. Unlike
// that, it needs no "helm repo add" for a public repository.
// ponytail: two deploys at once that share a chart directory both download into it.
func downloadDependencies(dir string, deps []*v2.Dependency, settings *cli.EnvSettings) error {
	private, err := os.MkdirTemp("", "smurf-repos-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(private) }()

	config := filepath.Join(private, "repositories.yaml")
	if err := neededRepositories(deps, settings.RepositoryConfig).WriteFile(config, 0o600); err != nil {
		return fmt.Errorf("failed to write the list of repositories: %w", err)
	}
	client, err := newOCIClient(settings)
	if err != nil {
		return fmt.Errorf("failed to create registry client: %w", err)
	}
	// Not to stdout, which can be the rendered chart.
	_, _ = fmt.Fprintf(os.Stderr, "📥 Downloading the dependencies of %s...\n", dir)
	var log strings.Builder
	manager := &downloader.Manager{
		Out:              &log,
		ChartPath:        dir,
		Getters:          getter.All(settings),
		RegistryClient:   client,
		RepositoryConfig: config,
		RepositoryCache:  private,
		ContentCache:     settings.ContentCache,
	}
	err = manager.Build()
	// Of a repository that does not answer, Helm only says in the log why.
	if _, reason, found := strings.Cut(log.String(), "\n\t"); err != nil && found {
		reason, _, _ = strings.Cut(reason, "\n")
		return errors.New(reason)
	}
	return err
}

// neededRepositories lists the repositories of the dependencies: the user's own
// entry, which can have a login, or else just the address.
func neededRepositories(deps []*v2.Dependency, userConfig string) *repo.File {
	needed := repo.NewFile()
	user, err := repo.LoadFile(userConfig)
	if err != nil {
		user = repo.NewFile() // a CI runner has none
	}
	for i, dep := range deps {
		if dep.Repository == "" || strings.HasPrefix(dep.Repository, "file://") || registry.IsOCI(dep.Repository) {
			continue
		}
		entry := &repo.Entry{Name: fmt.Sprintf("smurf-%d", i), URL: strings.TrimSuffix(dep.Repository, "/")}
		for _, e := range user.Repositories {
			if strings.TrimSuffix(e.URL, "/") == entry.URL || dep.Repository == "@"+e.Name || dep.Repository == "alias:"+e.Name {
				entry = e
				break
			}
		}
		if strings.Contains(entry.URL, "://") { // Helm reports an unknown alias
			needed.Update(entry)
		}
	}
	return needed
}
