package helm

import (
	"os"
	"path/filepath"
	"testing"

	"helm.sh/helm/v4/pkg/chart/v2/util"
)

func TestHelmLint_FailsOnErrorsOnly(t *testing.T) {
	dir := t.TempDir()
	path, err := util.Create("demo", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := HelmLint(path, nil, false); err != nil {
		t.Errorf("a chart with only an info note must pass: %v", err)
	}
	if err := os.WriteFile(filepath.Join(path, "templates", "bad.yaml"), []byte("{{ .Values.x | nofunc }}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if HelmLint(path, nil, false) == nil {
		t.Error("a chart with a broken template must fail")
	}
	if HelmLint(filepath.Join(dir, "nope"), nil, false) == nil {
		t.Error("a missing chart must fail")
	}
}
