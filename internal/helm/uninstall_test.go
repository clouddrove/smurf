package helm

import (
	"errors"
	"io"
	"testing"

	"helm.sh/helm/v4/pkg/action"
	kubefake "helm.sh/helm/v4/pkg/kube/fake"
	rcommon "helm.sh/helm/v4/pkg/release/common"
	release "helm.sh/helm/v4/pkg/release/v1"
	"helm.sh/helm/v4/pkg/storage"
	"helm.sh/helm/v4/pkg/storage/driver"
)

func TestUninstallRelease(t *testing.T) {
	mem := driver.NewMemory()
	mem.SetNamespace("prod")
	client := &kubefake.FailingKubeClient{PrintingKubeClient: kubefake.PrintingKubeClient{Out: io.Discard}}
	cfg := action.NewConfiguration()
	cfg.Releases = storage.Init(mem)
	cfg.KubeClient = client
	opts := UninstallOptions{ReleaseName: "api", Namespace: "prod"}

	if err := uninstallRelease(cfg, opts, false); !errors.Is(err, driver.ErrReleaseNotFound) {
		t.Errorf("a missing release must be an error, got %v", err)
	}
	opts.IgnoreNotFound = true
	if err := uninstallRelease(cfg, opts, false); err != nil {
		t.Errorf("with IgnoreNotFound: %v", err)
	}

	if err := cfg.Releases.Create(&release.Release{Name: "api", Namespace: "prod", Version: 1, Info: &release.Info{Status: rcommon.StatusDeployed}}); err != nil {
		t.Fatal(err)
	}
	client.WaitForDeleteError = errors.New("still there")
	if err := uninstallRelease(cfg, opts, false); err == nil {
		t.Error("objects that do not go away must be an error")
	}
}
