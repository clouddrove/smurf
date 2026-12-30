package helm

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The preview must show what an upgrade would deploy: the last values file wins.
func TestRenderTemplate_LastValuesFileWins(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "c/Chart.yaml"), "apiVersion: v2\nname: c\nversion: 0.1.0\n")
	write(t, filepath.Join(dir, "c/templates/x.yaml"), "env: {{ .Values.app.env }}\nkept: {{ .Values.app.kept }}\n")
	base := write(t, filepath.Join(dir, "base.yaml"), "app: {env: base, kept: yes-please}\n")
	prod := write(t, filepath.Join(dir, "prod.yaml"), "app: {env: prod}\n")

	got, err := renderTemplate("r", filepath.Join(dir, "c"), "default", "", []string{base, prod})
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\n# Source: c/templates/x.yaml\nenv: prod\nkept: yes-please\n\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestHelmSettings_FollowsTheHelmEnvironment(t *testing.T) {
	t.Setenv("HELM_REPOSITORY_CONFIG", "/somewhere/repos.yaml")
	if got := helmSettings("").RepositoryConfig; got != "/somewhere/repos.yaml" {
		t.Errorf("RepositoryConfig = %q; the environment was ignored", got)
	}
	if got := helmSettings("/dir").RepositoryConfig; got != filepath.Join("/dir", "repositories.yaml") {
		t.Errorf("RepositoryConfig = %q; an explicit directory should win", got)
	}
}
