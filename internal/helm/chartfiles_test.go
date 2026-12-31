package helm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repo "helm.sh/helm/v4/pkg/repo/v1"
	corev1 "k8s.io/api/core/v1"
)

func TestLoadChart(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "charts/app/Chart.yaml", "apiVersion: v2\nname: app\nversion: 0.1.0\n")
	if _, err := LoadChart("charts/app", "", "", newSettings()); err != nil {
		t.Errorf("a chart on disk was taken for one of a repository: %v", err)
	}

	write(t, "charts/app/Chart.yaml", "apiVersion: v2\nname: app\nversion: 0.1.0\ndependencies: [{name: redis, version: 1.0.0, repository: https://example.invalid}]\n")
	if _, err := LoadChart("charts/app", "", "", newSettings()); err == nil || !strings.Contains(err.Error(), `charts/app: Get "https://example.invalid/index.yaml"`) {
		t.Errorf("a dependency that cannot be downloaded must be an error, got %v", err)
	}
}

func TestTemplateKeepsHooks(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "c/Chart.yaml", "apiVersion: v2\nname: c\nversion: 0.1.0\n")
	write(t, "c/templates/x.yaml", configMap("plain", "1"))
	write(t, "c/templates/hook.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: migrate, annotations: {helm.sh/hook: pre-install}}\n")
	got, err := renderTemplate("r", "c", "default", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "plain") || !strings.Contains(got, "name: migrate") {
		t.Errorf("got:\n%s", got)
	}
}

func TestPodFailureReasonIsRedacted(t *testing.T) {
	pods := []corev1.Pod{{Status: corev1.PodStatus{Phase: corev1.PodFailed}}}
	got := collectPodFailures(t.Context(), pods, func(context.Context, *corev1.Pod) string {
		return "cannot connect to postgres://app:hunter2pw@db:5432"
	})
	if len(got) != 1 || strings.Contains(got[0].Reason, "hunter2pw") {
		t.Errorf("got %+v", got)
	}
}

func TestRepoAddAndUpdate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HELM_REPOSITORY_CONFIG", filepath.Join(dir, "repositories.yaml"))
	t.Setenv("HELM_REPOSITORY_CACHE", filepath.Join(dir, "cache"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("apiVersion: v1\nentries: {}\n"))
	}))
	defer server.Close()
	add := func(name, password string) error {
		return Repo_Add([]string{name, server.URL}, "user", password, "", "", "", "", false)
	}

	for _, password := range []string{"old", "new"} {
		if err := add("local", password); err != nil {
			t.Fatal(err)
		}
	}
	file, err := repo.LoadFile(os.Getenv("HELM_REPOSITORY_CONFIG"))
	if err != nil || file.Get("local").Password != "new" {
		t.Errorf("the new password was not stored: %v", err)
	}
	if add("a/b", "") == nil {
		t.Error("a name with a slash cannot be used and must be an error")
	}
	if err := Repo_Update([]string{"local", "typo"}, "", false); err == nil || !strings.Contains(err.Error(), "typo") {
		t.Errorf("an unknown repository must be an error, got %v", err)
	}
}

func TestCreateChartAtPath(t *testing.T) {
	dir := t.TempDir()
	if err := CreateChart("./charts/app", dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "charts/app/Chart.yaml")); err != nil {
		t.Error(err)
	}
}
