package helm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	ichart "helm.sh/helm/v4/pkg/chart"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/downloader"
	"helm.sh/helm/v4/pkg/getter"
	repo "helm.sh/helm/v4/pkg/repo/v1"
)

var oci string = "oci://"

// HelmInstall handles chart installation with three possible sources:
// 1. Remote repository URL (e.g., "https://prometheus-community.github.io/helm-charts")
// 2. Local repository reference (e.g., "prometheus-community/prometheus")
// 3. Local chart path (e.g., "./mychart")
func HelmInstall(
	releaseName, chartRef, namespace string, valuesFiles []string,
	duration time.Duration, atomic, debug bool,
	setValues, setLiteralValues []string, repoURL, version string,
	wait bool, useAI bool,
) error {
	fmt.Printf("📦 Ensuring namespace '%s' exists...\n", namespace)
	if err := ensureNamespace(namespace); err != nil {
		return err
	}

	fmt.Printf("⚙️  Initializing Helm configuration...\n")
	settings := newSettings()
	settings.SetNamespace(namespace)
	actionConfig, err := newActionConfig(settings, namespace, debug)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	fmt.Printf("🛠️  Setting up install action...\n")
	client := action.NewInstall(actionConfig)
	client.ReleaseName = releaseName
	client.Namespace = namespace
	client.RollbackOnFailure = atomic
	client.WaitStrategy = waitStrategy(wait || atomic)
	client.ServerSideApply = false // as Helm 3 does, so it can manage the release too
	client.Timeout = duration
	client.CreateNamespace = true
	client.PostRenderer = patchedBy(Kustomize)
	client.PostRenderStrategy = action.PostRenderStrategyNoHooks

	fmt.Printf("📊 Loading chart '%s'...\n", chartRef)
	chartObj, err := LoadChart(chartRef, repoURL, version, settings)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	// Load and merge values
	fmt.Printf("📝 Processing values and configurations...\n")
	vals, err := loadAndMergeValuesWithSets(valuesFiles, setValues, setLiteralValues, debug)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	if _, err := prepareCRDs(context.Background(), actionConfig, chartObj, true); err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	fmt.Printf("🚀 Installing release '%s'...\n", releaseName)

	// Run Helm install
	rel, err := client.Run(chartObj, vals)
	if err != nil {
		if client, clientErr := getKubeClient(); clientErr == nil {
			pods, _ := getPods(namespace, releaseName)
			err = withPodReasons(err, client, pods)
		}
		_, _ = fmt.Fprintf(os.Stderr, "\n%s\n", pterm.Red("The installation of "+releaseName+" failed."))
		printUnreadyPods(os.Stderr, namespace, releaseName, nil)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	installed, err := v1Release(rel)
	if err != nil {
		return err
	}
	fmt.Printf("🔍 Checking that the release is healthy...\n")
	if err := verifyFinalReadiness(installed, duration, nil, debug); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "\n%s\n", pterm.Red("The installation of "+releaseName+" failed."))
		printUnreadyPods(os.Stderr, namespace, releaseName, nil)
		err = undoIf(atomic, actionConfig, installed, duration, err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	kube, err := getKubeClient()
	if err != nil {
		return err
	}
	printRelease(kube, installed)
	fmt.Printf("\n✅ %s is installed and healthy in namespace %s\n", releaseName, namespace)
	return nil
}

// LoadChart determines the chart source and loads it appropriately
func LoadChart(chartRef, repoURL, version string, settings *cli.EnvSettings) (*chart.Chart, error) {
	// Check if it's an OCI registry reference
	if strings.HasPrefix(chartRef, oci) {
		fmt.Printf("🐳 Loading OCI chart from registry...\n")
		return LoadOCIChart(chartRef, version, settings, false)
	}

	if repoURL != "" {
		fmt.Printf("🌐 Loading remote chart from repository...\n")
		return LoadRemoteChart(chartRef, repoURL, version, settings)
	}

	// Like helm, prefer a chart on disk: "charts/app" can be both.
	_, statErr := os.Stat(chartRef)
	if statErr != nil && strings.Contains(chartRef, "/") && !strings.HasPrefix(chartRef, ".") && !filepath.IsAbs(chartRef) {
		fmt.Printf("📂 Loading chart from local repository...\n")
		return LoadFromLocalRepo(chartRef, version, settings)
	}

	// Handle local chart file or directory
	return loadChartFiles(chartRef)
}

// loadChartFiles reads a chart. Dependencies that are missing in a directory are
// downloaded. Without them, they would silently be left out of the release.
func loadChartFiles(path string) (*chart.Chart, error) {
	ch, err := loader.Load(path)
	if err != nil {
		return nil, err
	}
	missing := checkDependencies(ch)
	if missing == nil {
		return ch, nil
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() || ReadOnly {
		return nil, fmt.Errorf("%w: run \"helm dependency build %s\" first", missing, path)
	}
	if err := downloadDependencies(path, ch.Metadata.Dependencies, newSettings()); err != nil {
		return nil, fmt.Errorf("failed to download the dependencies of %s: %w", path, err)
	}
	if ch, err = loader.Load(path); err != nil {
		return nil, err
	}
	return ch, checkDependencies(ch)
}

func checkDependencies(ch *chart.Chart) error {
	required := make([]ichart.Dependency, 0, len(ch.Metadata.Dependencies))
	for _, dependency := range ch.Metadata.Dependencies {
		required = append(required, dependency)
	}
	return action.CheckDependencies(ch, required)
}

// LoadOCIChart loads a chart from an OCI registry. The chart is pulled into an
// empty directory, so no other chart can be taken for it.
func LoadOCIChart(chartRef, version string, settings *cli.EnvSettings, debug bool) (*chart.Chart, error) {
	client, err := newOCIClient(settings)
	if err != nil {
		return nil, fmt.Errorf("failed to create registry client: %w", err)
	}
	dir, err := os.MkdirTemp("", "smurf-chart-*")
	if err != nil {
		return nil, fmt.Errorf("failed to create a directory for the chart: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	pull := action.NewPull(action.WithConfig(&action.Configuration{RegistryClient: client}))
	pull.Settings = settings
	pull.Version = version
	pull.DestDir = dir

	fmt.Printf("⬇️  Pulling OCI chart: %s...\n", chartRef)
	out, err := pull.Run(chartRef)
	if err != nil {
		return nil, fmt.Errorf("failed to pull chart %s: %w", chartRef, err)
	}
	if debug {
		pterm.Println(out)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.tgz"))
	if err != nil {
		return nil, err
	}
	if len(files) != 1 {
		return nil, fmt.Errorf("pulling %s gave %d charts, expected one", chartRef, len(files))
	}
	return loadChartFiles(files[0])
}

// loadFromLocalRepo loads a chart from a local repository
func LoadFromLocalRepo(chartRef, version string, settings *cli.EnvSettings) (*chart.Chart, error) {
	repoName := strings.Split(chartRef, "/")[0]
	chartName := strings.Split(chartRef, "/")[1]

	repoFile, err := repo.LoadFile(settings.RepositoryConfig)
	if err != nil {
		pterm.Error.Printfln("failed to load repository file: %v", err)
		return nil, fmt.Errorf("failed to load repository file: %v", err)
	}

	repoURL := ""
	for _, r := range repoFile.Repositories {
		if r.Name == repoName {
			repoURL = r.URL
			break
		}
	}

	if repoURL == "" {
		pterm.Error.Printfln("repository %s not found in local repositories", repoName)
		return nil, fmt.Errorf("repository %s not found in local repositories", repoName)
	}

	return LoadRemoteChart(chartName, repoURL, version, settings)
}

// loadRemoteChart downloads and loads a chart from a remote repository
func LoadRemoteChart(chartName, repoURL string, version string, settings *cli.EnvSettings) (*chart.Chart, error) {
	fmt.Printf("🔗 Connecting to repository %s...\n", repoURL)
	repoEntry := &repo.Entry{
		Name: "temp-repo",
		URL:  repoURL,
	}

	chartRepo, err := repo.NewChartRepository(repoEntry, getter.All(settings))
	if err != nil {
		return nil, fmt.Errorf("failed to create chart repository: %v", err)
	}

	fmt.Printf("📥 Downloading repository index...\n")
	if _, err := chartRepo.DownloadIndexFile(); err != nil {
		return nil, fmt.Errorf("failed to download index file: %v", err)
	}

	fmt.Printf("🔍 Finding chart %s in repository...\n", chartName)
	chartURL, err := repo.FindChartInRepoURL(repoURL, chartName, getter.All(settings), repo.WithChartVersion(version))
	if err != nil {
		return nil, fmt.Errorf("failed to find chart in repository: %v", err)
	}

	fmt.Printf("⬇️  Downloading chart...\n")
	chartDownloader := downloader.ChartDownloader{
		ContentCache: settings.ContentCache,
		Out:          os.Stdout,
		Getters:      getter.All(settings),
		Options:      []getter.Option{},
	}

	chartPath, _, err := chartDownloader.DownloadTo(chartURL, version, settings.RepositoryCache)
	if err != nil {
		return nil, fmt.Errorf("failed to download chart: %v", err)
	}

	fmt.Printf("📦 Loading chart into memory...\n")
	return loadChartFiles(chartPath)
}
