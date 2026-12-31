package docker

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoginFor(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", dir)
	saved := func(user string) string {
		return `{"auth":"` + base64.StdEncoding.EncodeToString([]byte(user+":fake")) + `"}`
	}
	config := `{"auths":{"registry.gitlab.com":` + saved("gitlab") + `,"ghcr.io":` + saved("github") + `,"https://index.docker.io/v1/":` + saved("hub") + `}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ image, env, want string }{
		{"registry.gitlab.com/acme/app:v1", "", "gitlab"},
		{"registry.gitlab.com/acme/app:v1", "env", "gitlab"}, // not the Docker Hub login
		{"ghcr.io/acme/app:v1", "env", "github"},
		{"acme/app:v1", "", "hub"},
		{"acme/app:v1", "env", "env"},
		{"harbor.example.com/acme/app:v1", "env", "env"},
		{"localhost:5000/app:v1", "", ""},
	} {
		t.Setenv("DOCKER_USERNAME", tc.env)
		t.Setenv("DOCKER_PASSWORD", tc.env)
		if err := CheckLogin(tc.image); err != nil {
			t.Errorf("%s: %v", tc.image, err)
		}
		if got, err := loginFor(t.Context(), tc.image); err != nil || got.Username != tc.want {
			t.Errorf("%s with %q: got %q, %v, want %q", tc.image, tc.env, got.Username, err, tc.want)
		}
	}

	t.Setenv("DOCKER_CONFIG", t.TempDir())
	if err := CheckLogin("ghcr.io/acme/app:v1"); err == nil {
		t.Error("the Docker Hub login would be sent to GHCR")
	}
	t.Setenv("DOCKER_USERNAME", "")
	if err := CheckLogin("acme/app:v1"); err == nil || !strings.Contains(err.Error(), "docker login") {
		t.Errorf("Docker Hub without a login: %v", err)
	}
}
