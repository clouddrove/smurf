package selm

import (
	"os"
	"strings"
	"testing"

	"github.com/clouddrove/smurf/configs"
)

// Runs only the hook, never the command, so no cluster is contacted.
func TestEnvironmentSetsNamespace(t *testing.T) {
	t.Chdir(t.TempDir())
	const yaml = "selm: {namespace: base}\nenvironments: {prod: {selm: {namespace: prod}}}"
	if err := os.WriteFile("smurf.yaml", []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	hook := func(env string) error {
		t.Setenv("SMURF_ENV", env)
		configs.Namespace = "default"
		return selmCmd.PersistentPreRunE(upgradeCmd, []string{"api", "./chart"})
	}

	if err := hook(""); err != nil || configs.Namespace != "default" {
		t.Errorf("without an environment nothing changes: %q, %v", configs.Namespace, err)
	}
	if err := hook("prod"); err != nil || configs.Namespace != "prod" {
		t.Errorf("namespace = %q, %v", configs.Namespace, err)
	}
	if err := hook("nope"); err == nil || !strings.Contains(err.Error(), "prod") {
		t.Errorf("an unknown environment must fail and list the valid ones: %v", err)
	}
}
