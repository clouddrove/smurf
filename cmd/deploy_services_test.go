package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func TestServiceDirs(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dir := range []string{"services/api", "services/web", "services/docs"} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if dir != "services/docs" {
			if err := os.WriteFile(filepath.Join(dir, "smurf.yaml"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := serviceDirs([]string{"services/web", "services/*"})
	if err != nil || !slices.Equal(got, []string{"services/web", "services/api"}) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, bad := range []string{"services/docs", "servcies/*", "["} {
		if _, err := serviceDirs([]string{bad}); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestServiceArgs(t *testing.T) {
	flags := pflag.NewFlagSet("deploy", pflag.ContinueOnError)
	flags.StringArray("dir", nil, "")
	flags.Int("parallel", 1, "")
	flags.Int("timeout", 600, "")
	flags.String("env", "", "")
	if err := flags.Parse([]string{"--dir=a", "--parallel=2", "--env=prod"}); err != nil {
		t.Fatal(err)
	}
	if got := serviceArgs(flags); !slices.Equal(got, []string{"deploy", "--env=prod"}) {
		t.Errorf("got %v", got)
	}
}

func TestDeployServices(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GITHUB_OUTPUT", "/must/not/reach/a/service")
	for _, dir := range []string{"api", "bad", "web"} {
		if err := os.Mkdir(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	smurf, err := filepath.Abs("smurf")
	if err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
echo "log of $(basename "$PWD")" >&2
[ -z "$GITHUB_OUTPUT" ] || exit 3
case "$PWD" in
  */bad) echo '{"status":"error","error":"no image"}'; exit 1 ;;
esac
echo '{"status":"ok","data":{"image":"'"$(basename "$PWD")"':v1"}}'
`
	if err := os.WriteFile(smurf, []byte(script), 0o700); err != nil { // #nosec G306 -- has to be executable
		t.Fatal(err)
	}
	for _, parallel := range []int{1, 2} {
		checkServices(t, smurf, parallel)
	}
}

func checkServices(t *testing.T, smurf string, parallel int) {
	t.Helper()
	report, err := deployServices(t.Context(), smurf, []string{"api", "bad", "web"}, nil, parallel, true)
	if err == nil || !strings.Contains(err.Error(), "1 of 3 services failed: bad") {
		t.Errorf("error = %v", err)
	}
	if len(report.Services) != 3 {
		t.Fatalf("got %+v", report)
	}
	api, bad, web := report.Services[0], report.Services[1], report.Services[2]
	if api.Status != "ok" || string(api.Data) != `{"image":"api:v1"}` || web.Status != "ok" {
		t.Errorf("api = %+v, web = %+v", api, web)
	}
	if bad.Status != "error" || bad.Error != "no image" {
		t.Errorf("bad = %+v", bad)
	}
	if s := report.summary(); !strings.Contains(s, "❌") || !strings.Contains(s, "`web`") {
		t.Errorf("summary: %s", s)
	}
}
