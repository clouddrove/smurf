package helm

import (
	"testing"

	chart "helm.sh/helm/v4/pkg/chart/v2"
	chartutil "helm.sh/helm/v4/pkg/chart/v2/util"
	"helm.sh/helm/v4/pkg/cli"
)

// A failed pull used to load whichever chart was in Helm's cache, so an upgrade
// could deploy a different application.
func TestLoadOCIChart_FailedPullIgnoresCachedCharts(t *testing.T) {
	settings := cli.New()
	settings.RepositoryCache = t.TempDir()
	settings.RegistryConfig = t.TempDir() + "/config.json"
	other := &chart.Chart{Metadata: &chart.Metadata{APIVersion: "v2", Name: "other", Version: "0.1.0"}}
	if _, err := chartutil.Save(other, settings.RepositoryCache); err != nil {
		t.Fatal(err)
	}

	got, err := LoadOCIChart("oci://127.0.0.1:1/charts/wanted", "1.0.0", settings, false)
	if err == nil {
		t.Fatalf("a pull that cannot work returned the chart %q", got.Name())
	}
}
