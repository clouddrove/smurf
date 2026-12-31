package helm

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"helm.sh/helm/v4/pkg/postrenderer"
	"sigs.k8s.io/kustomize/api/krusty"
	"sigs.k8s.io/kustomize/api/types"
	"sigs.k8s.io/kustomize/kyaml/filesys"
	"sigs.k8s.io/yaml"
)

// Kustomize is the directory of a Kustomize component that changes what the
// chart renders. Empty changes nothing.
var Kustomize string

type kustomizer struct{ dir string }

// patchedBy returns a post-renderer for the component, or nil without one.
func patchedBy(dir string) postrenderer.PostRenderer {
	if dir == "" {
		return nil // not a nil *kustomizer, which Helm would call
	}
	return kustomizer{dir}
}

// Run applies the component to the rendered chart. Helm calls it without the
// hooks: a chart may have an object both as a hook and as a template, and
// Kustomize refuses to see one twice.
func (k kustomizer) Run(rendered *bytes.Buffer) (*bytes.Buffer, error) {
	if len(bytes.TrimSpace(rendered.Bytes())) == 0 {
		return rendered, nil // a chart with hooks only
	}
	component, err := filepath.Abs(k.dir)
	if err != nil {
		return nil, err
	}
	// Kustomize compares real paths, and on a Mac the temporary directory is a link.
	if component, err = filepath.EvalSymlinks(component); err != nil {
		return nil, fmt.Errorf("cannot read the kustomize directory: %w", err)
	}
	base, err := os.MkdirTemp("", "smurf-kustomize-*") // with the rights of the owner only
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(base) }()
	if base, err = filepath.EvalSymlinks(base); err != nil {
		return nil, err
	}
	relative, err := filepath.Rel(base, component)
	if err != nil {
		return nil, fmt.Errorf("cannot use the kustomize directory: %w", err)
	}

	const chart = "chart.yaml"
	root, err := yaml.Marshal(types.Kustomization{Resources: []string{chart}, Components: []string{filepath.ToSlash(relative)}})
	if err != nil {
		return nil, err
	}
	err = errors.Join(
		os.WriteFile(filepath.Join(base, chart), rendered.Bytes(), 0o600),
		os.WriteFile(filepath.Join(base, "kustomization.yaml"), root, 0o600))
	if err != nil {
		return nil, err
	}
	built, err := krusty.MakeKustomizer(krusty.MakeDefaultOptions()).Run(filesys.MakeFsOnDisk(), base)
	if err != nil {
		return nil, fmt.Errorf("kustomize cannot apply %s: %w", k.dir, err)
	}
	out, err := built.AsYaml()
	return bytes.NewBuffer(out), err
}
