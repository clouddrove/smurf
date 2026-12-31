package helm

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/util"
	"helm.sh/helm/v4/pkg/repo/v1"
)

// chartRepository serves the chart "redis" in the versions 1.0.0 and 1.1.0.
func chartRepository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, version := range []string{"1.0.0", "1.1.0"} {
		c := &v2.Chart{Metadata: &v2.Metadata{APIVersion: "v2", Name: "redis", Version: version}}
		if _, err := util.Save(c, dir); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(server.Close)
	index, err := repo.IndexDirectory(dir, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := index.WriteFile(filepath.Join(dir, "index.yaml"), 0o600); err != nil {
		t.Fatal(err)
	}
	return server.URL
}

func TestDownloadDependencies(t *testing.T) {
	home := t.TempDir() // the Helm files of the user must not change
	t.Setenv("HELM_REPOSITORY_CONFIG", filepath.Join(home, "repositories.yaml"))
	t.Setenv("HELM_REPOSITORY_CACHE", filepath.Join(home, "cache"))
	t.Setenv("HELM_CONTENT_CACHE", t.TempDir())
	url := chartRepository(t)

	dir := t.TempDir()
	body := fmt.Sprintf("apiVersion: v2\nname: web\nversion: 0.1.0\ndependencies:\n  - {name: redis, version: ^1.0.0, repository: %q}\n", url)
	if err := os.WriteFile(filepath.Join(dir, "Chart.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := func(want string) {
		t.Helper()
		c, err := loadChartFiles(dir)
		if err != nil {
			t.Fatal(err)
		}
		if deps := c.Dependencies(); len(deps) != 1 || deps[0].Metadata.Version != want {
			t.Errorf("got the dependencies %v, want redis %s", deps, want)
		}
	}

	ReadOnly = true
	_, err := loadChartFiles(dir)
	ReadOnly = false
	if err == nil || !strings.Contains(err.Error(), "helm dependency build") {
		t.Errorf("read only: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "charts")); err == nil {
		t.Error("read only, but something was downloaded")
	}

	loaded("1.1.0") // the newest that fits, and it writes Chart.lock

	// A clean checkout with the lock file gets the locked version.
	lock := filepath.Join(dir, "Chart.lock")
	locked, err := os.ReadFile(lock) // #nosec G304 -- a file of this test
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "charts")); err != nil {
		t.Fatal(err)
	}
	loaded("1.1.0")
	if again, err := os.ReadFile(lock); err != nil || string(again) != string(locked) { // #nosec G304 -- a file of this test
		t.Errorf("Chart.lock changed: %v", err)
	}
	if left, _ := os.ReadDir(home); len(left) != 0 {
		t.Errorf("wrote to the Helm files of the user: %v", left)
	}
}

func TestNeededRepositories(t *testing.T) {
	config := filepath.Join(t.TempDir(), "repositories.yaml")
	user := repo.NewFile()
	user.Update(&repo.Entry{Name: "corp", URL: "https://charts.corp.test/", Username: "ci", Password: "x"}, &repo.Entry{Name: "other", URL: "https://other.test"})
	if err := user.WriteFile(config, 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range neededRepositories([]*v2.Dependency{
		{Name: "a", Repository: "https://charts.corp.test"}, {Name: "b", Repository: "@corp"},
		{Name: "c", Repository: "https://public.test/"}, {Name: "d", Repository: "file://../d"},
		{Name: "e", Repository: "oci://r.test/e"}, {Name: "f"}, {Name: "g", Repository: "@nope"},
	}, config).Repositories {
		got = append(got, e.Name+" "+e.URL+" "+e.Username)
	}
	if want := "corp https://charts.corp.test/ ci,smurf-2 https://public.test "; strings.Join(got, ",") != want {
		t.Errorf("got %q, want %q", strings.Join(got, ","), want)
	}
}
