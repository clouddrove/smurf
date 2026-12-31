package selm

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/clouddrove/smurf/configs"
)

// Runs only the hook, never the command, so no cluster is contacted.
func TestEnvironmentSetsNamespaceAndValues(t *testing.T) {
	t.Chdir(t.TempDir())
	const yaml = "selm: {namespace: base}\nenvironments: {prod: {selm: {namespace: prod, fileName: values-prod.yaml}}}"
	if err := os.WriteFile("smurf.yaml", []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	hook := func(env string) error {
		t.Setenv("SMURF_ENV", env)
		configs.Namespace, configs.File = "default", nil
		return selmCmd.PersistentPreRunE(upgradeCmd, []string{"api", "./chart"})
	}

	if err := hook(""); err != nil || configs.Namespace != "default" {
		t.Errorf("without an environment nothing changes: %q, %v", configs.Namespace, err)
	}
	if err := hook("prod"); err != nil || configs.Namespace != "prod" {
		t.Errorf("namespace = %q, %v", configs.Namespace, err)
	}
	if !slices.Equal(configs.File, []string{"values-prod.yaml"}) {
		t.Errorf("values files = %q, want those of the environment", configs.File)
	}
	if err := hook("nope"); err == nil || !strings.Contains(err.Error(), "prod") {
		t.Errorf("an unknown environment must fail and list the valid ones: %v", err)
	}
}

// Every selm command shares configs.Namespace, so one default would leak into
// the others and hide the namespace of smurf.yaml.
func TestNamespaceComesFromTheFlagThenTheConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("smurf.yaml", []byte("selm: {releaseName: api, chartName: ./chart, namespace: prod}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range selmCmd.Commands() {
		if f := command.Flags().Lookup("namespace"); f != nil && command != listCmd && f.DefValue != "" {
			t.Errorf("%s: the default namespace must stay empty, got %q", command.Name(), f.DefValue)
		}
	}
	for flag, want := range map[string]string{"": "prod", "default": "default", "dev": "dev"} {
		configs.Namespace = flag
		if _, _, err := releaseAndChart(nil); err != nil || configs.Namespace != want {
			t.Errorf("--namespace %q gives %q, want %q (%v)", flag, configs.Namespace, want, err)
		}
	}
	configs.Namespace = ""
	if _, _, err := releaseAndChart([]string{"api", "./chart"}); err != nil || configs.Namespace != "default" {
		t.Errorf("with a release and chart: %q, %v", configs.Namespace, err)
	}
}
