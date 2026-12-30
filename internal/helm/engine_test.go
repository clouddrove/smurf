package helm

import (
	"testing"

	"helm.sh/helm/v4/pkg/kube"
	release "helm.sh/helm/v4/pkg/release/v1"
)

// These choices keep releases made by Helm 3 working. Changing one is a change
// in behaviour for every existing release, not a cleanup.
func TestHelm3Compatibility(t *testing.T) {
	if got := waitStrategy(true); got != kube.LegacyStrategy {
		t.Errorf("waiting uses %q; the watcher needs permissions that Helm 3 did not", got)
	}
	if got := waitStrategy(false); got != kube.HookOnlyStrategy {
		t.Errorf("not waiting uses %q; Helm 3 still waited for hooks", got)
	}
	if got := serverSideApply(false); got != "auto" {
		t.Errorf("serverSideApply(false) = %q; auto keeps the method a release already uses", got)
	}
	if got := serverSideApply(true); got != "false" {
		t.Errorf("serverSideApply(true) = %q; Helm refuses force with server-side apply", got)
	}
}

func TestV1Release_RejectsUnknownFormats(t *testing.T) {
	if rel, err := v1Release(&release.Release{Name: "api"}); err != nil || rel.Name != "api" {
		t.Errorf("rel = %v, err = %v", rel, err)
	}
	if _, err := v1Release("something else"); err == nil {
		t.Error("an unknown release format should be an error, not a panic")
	}
}
