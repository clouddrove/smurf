package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/clouddrove/smurf/configs"
)

func TestBuildOptions(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	for path, body := range map[string]string{
		"Dockerfile": "", "app/Dockerfile": "", "app/docker/arm.Dockerfile": "",
		"smurf.yaml": "sdkr:\n  context: app\n  dockerfile: docker/arm.Dockerfile\n  target: run\n  platform: linux/arm64\n  cache: r/c:cache\n  buildArgs: {LIST: \"a,b\", V: \"${V}\"}\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("V", "7")
	t.Cleanup(func() {
		configs.ContextDir, configs.DockerfilePath, configs.Target, configs.BuildArgs = "", "", "", nil
	})

	got, err := BuildOptions()
	if err != nil {
		t.Fatal(err)
	}
	if got.ContextDir != filepath.Join(dir, "app") || got.DockerfilePath != filepath.Join(dir, "app/docker/arm.Dockerfile") ||
		got.Target != "run" || got.Platform != "linux/arm64" || got.Cache != "r/c:cache" ||
		!reflect.DeepEqual(got.BuildArgs, map[string]string{"LIST": "a,b", "V": "7"}) {
		t.Errorf("from smurf.yaml: %+v", got)
	}

	// A flag wins. With another context, the Dockerfile of smurf.yaml does not apply.
	configs.ContextDir, configs.Target, configs.BuildArgs = ".", "test", []string{"A=1"}
	if got, err = BuildOptions(); err != nil {
		t.Fatal(err)
	}
	if got.DockerfilePath != filepath.Join(dir, "Dockerfile") || got.Target != "test" || !reflect.DeepEqual(got.BuildArgs, map[string]string{"A": "1"}) {
		t.Errorf("with flags: %+v", got)
	}

	configs.DockerfilePath = "nope"
	if _, err = BuildOptions(); err == nil || !strings.Contains(err.Error(), "not found at "+filepath.Join(dir, "nope")) {
		t.Errorf("a missing Dockerfile: %v", err)
	}
}

func TestDeployInputs_BuildContext(t *testing.T) {
	cfg := &configs.Config{Sdkr: configs.SdkrConfig{Context: "../..", Dockerfile: "docker/api"}}
	if got := deployInputs(cfg); !reflect.DeepEqual(got, []string{"../..", ".", "../../docker/api"}) {
		t.Errorf("deployInputs = %v", got)
	}
}
