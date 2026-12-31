package helm

import (
	"strings"
	"testing"
)

func TestTemplateWithKustomize(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "c/Chart.yaml", "apiVersion: v2\nname: c\nversion: 0.1.0\n")
	write(t, "c/templates/x.yaml", configMap("plain", "1"))
	write(t, "c/templates/hook.yaml", strings.Replace(configMap("plain", "1"), "metadata:", "metadata:\n  annotations: {helm.sh/hook: pre-install}", 1))
	write(t, "patches/kustomization.yaml", `apiVersion: kustomize.config.k8s.io/v1alpha1
kind: Component
patches:
  - target: {kind: ConfigMap, name: plain}
    patch: |
      - {op: add, path: /metadata/annotations, value: {team: shop}}
`)
	defer func() { Kustomize = "" }()

	render := func(dir string) (string, error) {
		Kustomize = dir
		return renderTemplate("r", "./c", "n", "", nil)
	}
	if got, err := render(""); err != nil || strings.Contains(got, "team: shop") {
		t.Errorf("without patches: %v\n%s", err, got)
	}
	if got, err := render("patches"); err != nil || !strings.Contains(got, "team: shop") || !strings.Contains(got, "name: plain") {
		t.Errorf("with patches: %v\n%s", err, got)
	}
	if _, err := render("nope"); err == nil {
		t.Error("a missing directory was ignored")
	}
	write(t, "patches/kustomization.yaml", "kind: Kustomization\nnamePrefix: x-\n")
	if _, err := render("patches"); err == nil || !strings.Contains(err.Error(), "Component") {
		t.Errorf("not a component: %v", err)
	}
}
