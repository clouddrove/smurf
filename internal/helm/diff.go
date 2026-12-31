package helm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
	"github.com/pterm/pterm"
	"golang.org/x/term"
	"helm.sh/helm/v4/pkg/action"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	helmrelease "helm.sh/helm/v4/pkg/release"
	releaseutil "helm.sh/helm/v4/pkg/release/v1/util"
	"helm.sh/helm/v4/pkg/storage/driver"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"

	"github.com/clouddrove/smurf/internal/ci"
	"github.com/clouddrove/smurf/internal/redact"
)

const (
	diffAdd    = "add"
	diffChange = "change"
	diffRemove = "remove"

	// maskPrefix starts every masked value. The number after it tells two
	// values apart without revealing either.
	maskPrefix = "REDACTED (value "
)

// DiffOptions takes the same inputs as an upgrade.
type DiffOptions struct {
	Release, Chart, Namespace string
	ValuesFiles               []string
	Set, SetLiteral           []string
	RepoURL, Version          string
	Kustomize                 string // see the variable of this name
	UpdateCRDs                bool   // see the variable of this name
}

// DiffReport describes what an upgrade would change. It never holds the value
// of a Secret.
type DiffReport struct {
	Release    string         `json:"release"`
	Namespace  string         `json:"namespace"`
	HasChanges bool           `json:"has_changes"`
	Summary    DiffSummary    `json:"summary"`
	Changes    []ObjectChange `json:"changes"`
	// OutdatedCRDs differ from the chart, and the upgrade leaves them alone.
	OutdatedCRDs []string `json:"outdated_crds,omitempty"`
}

// DiffSummary counts objects by action.
type DiffSummary struct {
	Add    int `json:"add"`
	Change int `json:"change"`
	Remove int `json:"remove"`
}

// ObjectChange is one Kubernetes object an upgrade would act on.
type ObjectChange struct {
	Kind string `json:"kind"`
	// Namespace is empty for an object that belongs to the whole cluster.
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
	Action    string `json:"action"`
	// Diff is set only when an existing object changes.
	Diff string `json:"diff,omitempty"`

	text string // the diff for every action, for people
}

// DiffRelease compares the deployed release with what an upgrade would send. It
// reads from the cluster and changes nothing.
func DiffRelease(ctx context.Context, opts DiffOptions) (*DiffReport, error) {
	cfg, err := initActionConfig(opts.Namespace, false)
	if err != nil {
		return nil, err
	}
	return diffRelease(ctx, cfg, opts)
}

func diffRelease(ctx context.Context, cfg *action.Configuration, opts DiffOptions) (*DiffReport, error) {
	ch, err := loadChart(opts.Chart, opts.RepoURL, opts.Version, false)
	if err != nil {
		return nil, fmt.Errorf("failed to load chart: %w", err)
	}
	vals, err := loadAndMergeValuesWithSets(opts.ValuesFiles, opts.Set, opts.SetLiteral, false)
	if err != nil {
		return nil, fmt.Errorf("failed to load values: %w", err)
	}

	outdated := outdatedForDiff(ctx, cfg, ch, opts)
	deployed, next, err := renderBoth(ctx, cfg, opts, ch, vals)
	if err != nil {
		if len(outdated) > 0 {
			err = fmt.Errorf("%w. The cluster does not have these CRDs as the chart needs them: %s", err, strings.Join(crdNames(outdated), ", "))
		}
		return nil, err
	}

	report, err := compareManifests(deployed, next, opts.Namespace, clusterScope(cfg))
	if err != nil {
		return nil, err
	}
	report.Release = opts.Release
	if err := report.addCRDs(outdated, opts.UpdateCRDs); err != nil {
		return nil, err
	}
	return report, nil
}

// outdatedForDiff returns the definitions to report. A comparison that fails is
// a warning, as an account for CI may not be allowed to read them.
func outdatedForDiff(ctx context.Context, cfg *action.Configuration, ch *chart.Chart, opts DiffOptions) []outdatedCRD {
	if len(ch.CRDObjects()) == 0 {
		return nil
	}
	client, err := crdClient(cfg)
	var outdated []outdatedCRD
	if err == nil {
		outdated, err = findOutdatedCRDs(ctx, client, ch)
	}
	if err != nil {
		warnCRDs(fmt.Sprintf("The CRDs of the chart could not be compared with the cluster: %v", err))
		return nil
	}
	if _, err := cfg.Releases.Last(opts.Release); errors.Is(err, driver.ErrReleaseNotFound) && !opts.UpdateCRDs {
		return existing(outdated) // the first install creates the others
	}
	return outdated
}

// renderBoth returns the manifest of the deployed release, empty without one,
// and the one that an install or upgrade would send.
func renderBoth(ctx context.Context, cfg *action.Configuration, opts DiffOptions, ch *chart.Chart, vals map[string]any) (deployed, next string, err error) {
	var rendered helmrelease.Releaser
	last, err := cfg.Releases.Last(opts.Release)
	switch {
	case errors.Is(err, driver.ErrReleaseNotFound):
		client := action.NewInstall(cfg)
		client.DryRunStrategy = action.DryRunServer
		client.PostRenderer = patchedBy(opts.Kustomize)
		client.PostRenderStrategy = action.PostRenderStrategyNoHooks
		client.ReleaseName = opts.Release
		client.Namespace = opts.Namespace
		rendered, err = client.RunWithContext(ctx, ch, vals)
	case err != nil:
		return "", "", fmt.Errorf("failed to read release %s: %w", opts.Release, err)
	default:
		// Helm upgrades from the deployed revision, or from the last one when
		// none is deployed, as after a first install that failed.
		base, baseErr := cfg.Releases.Deployed(opts.Release)
		if errors.Is(baseErr, driver.ErrNoDeployedReleases) {
			base, baseErr = last, nil
		}
		if baseErr != nil {
			return "", "", fmt.Errorf("failed to read release %s: %w", opts.Release, baseErr)
		}
		rel, baseErr := v1Release(base)
		if baseErr != nil {
			return "", "", baseErr
		}
		deployed = rel.Manifest

		client := action.NewUpgrade(cfg)
		client.DryRunStrategy = action.DryRunServer
		client.PostRenderer = patchedBy(opts.Kustomize)
		client.PostRenderStrategy = action.PostRenderStrategyNoHooks
		client.Namespace = opts.Namespace
		rendered, err = client.RunWithContext(ctx, opts.Release, ch, vals)
	}
	if err != nil {
		return "", "", fmt.Errorf("failed to render the chart: %w", err)
	}
	rel, err := v1Release(rendered)
	if err != nil {
		return "", "", err
	}
	return deployed, rel.Manifest, nil
}

// clusterScope asks the cluster whether a kind lives outside namespaces. A kind
// it does not know is taken to be namespaced.
func clusterScope(cfg *action.Configuration) func(schema.GroupVersionKind) bool {
	namespaced := func(schema.GroupVersionKind) bool { return false }
	if cfg.RESTClientGetter == nil {
		return namespaced
	}
	mapper, err := cfg.RESTClientGetter.ToRESTMapper()
	if err != nil {
		return namespaced
	}
	return func(gvk schema.GroupVersionKind) bool {
		m, err := mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
		return err == nil && m.Scope.Name() == meta.RESTScopeNameRoot
	}
}

// manifestKey identifies an object the way Helm does. The API version is left
// out, so moving to a newer one is a change and not a removal.
type manifestKey struct{ group, kind, namespace, name string }

func compareManifests(deployed, next, namespace string, clusterScoped func(schema.GroupVersionKind) bool) (*DiffReport, error) {
	before, err := parseManifest(deployed, namespace, clusterScoped)
	if err != nil {
		return nil, fmt.Errorf("failed to read the deployed manifest: %w", err)
	}
	after, err := parseManifest(next, namespace, clusterScoped)
	if err != nil {
		return nil, fmt.Errorf("failed to read the new manifest: %w", err)
	}

	report := &DiffReport{Namespace: namespace, Changes: []ObjectChange{}}
	all := maps.Clone(before)
	maps.Copy(all, after)
	for key := range all {
		a, b := before[key], after[key]
		change := ObjectChange{Kind: key.kind, Namespace: key.namespace, Name: key.name}
		switch {
		case b == nil:
			change.Action = diffRemove
			report.Summary.Remove++
		case a == nil:
			change.Action = diffAdd
			report.Summary.Add++
		case !reflect.DeepEqual(a, b):
			change.Action = diffChange
			report.Summary.Change++
		default:
			continue
		}
		if change.text, err = objectDiff(a, b); err != nil {
			return nil, fmt.Errorf("failed to compare %s/%s: %w", key.kind, key.name, err)
		}
		if change.Action == diffChange {
			change.Diff = change.text
		}
		report.Changes = append(report.Changes, change)
	}

	// Removals come first, so a long list cannot hide them.
	order := []string{diffRemove, diffChange, diffAdd}
	slices.SortFunc(report.Changes, func(a, b ObjectChange) int {
		return cmp.Or(
			cmp.Compare(slices.Index(order, a.Action), slices.Index(order, b.Action)),
			cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	report.HasChanges = len(report.Changes) > 0
	return report, nil
}

func parseManifest(manifest, namespace string, clusterScoped func(schema.GroupVersionKind) bool) (map[manifestKey]map[string]any, error) {
	objects := map[manifestKey]map[string]any{}
	for _, doc := range releaseutil.SplitManifests(manifest) {
		var obj map[string]any
		if err := yaml.Unmarshal([]byte(doc), &obj); err != nil {
			return nil, err
		}
		for _, o := range unpackList(obj) {
			objects[keyOf(o, namespace, clusterScoped)] = o
		}
	}
	return objects, nil
}

// unpackList returns the objects of a list, or the Secrets inside it would not
// be masked. Any other object is returned as it is.
func unpackList(obj map[string]any) []map[string]any {
	if len(obj) == 0 {
		return nil
	}
	kind, _ := obj["kind"].(string)
	items, ok := obj["items"].([]any)
	if !ok || !strings.HasSuffix(kind, "List") {
		return []map[string]any{obj}
	}
	var objects []map[string]any
	for _, item := range items {
		if o, ok := item.(map[string]any); ok {
			objects = append(objects, unpackList(o)...)
		}
	}
	return objects
}

func keyOf(obj map[string]any, namespace string, clusterScoped func(schema.GroupVersionKind) bool) manifestKey {
	kind, _ := obj["kind"].(string)
	version, _ := obj["apiVersion"].(string)
	metadata, _ := obj["metadata"].(map[string]any)
	gvk := schema.FromAPIVersionAndKind(version, kind)
	key := manifestKey{group: gvk.Group, kind: kind}
	key.name, _ = metadata["name"].(string)
	if !clusterScoped(gvk) {
		key.namespace, _ = metadata["namespace"].(string)
		key.namespace = cmp.Or(key.namespace, namespace)
	}
	return key
}

// objectDiff returns a unified diff of two objects without secret values. A nil
// object is one that does not exist. The objects are modified.
func objectDiff(a, b map[string]any) (string, error) {
	m := masker{}
	var sides [2][]string
	for i, obj := range []map[string]any{a, b} {
		if obj == nil {
			continue
		}
		m.maskObject(obj)
		out, err := yaml.Marshal(obj)
		if err != nil {
			return "", err
		}
		lines := strings.SplitAfter(string(out), "\n")
		sides[i] = lines[:len(lines)-1]
	}
	text, err := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{A: sides[0], B: sides[1], Context: 3})
	if err != nil {
		return "", err
	}
	// Line by line, because a pattern may otherwise run on into the next line.
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		if !strings.Contains(line, maskPrefix) {
			lines[i] = redact.Secrets(line)
		}
	}
	return strings.Join(lines, ""), nil
}

// masker replaces values with a number that is the same for equal values of one
// key, so a diff shows that a value changed without showing the value.
type masker map[string][]string

func (m masker) mask(key string, value any) string {
	s := fmt.Sprint(value)
	i := slices.Index(m[key], s)
	if i < 0 {
		i = len(m[key])
		m[key] = append(m[key], s)
	}
	return fmt.Sprintf("%s%d)", maskPrefix, i+1)
}

func (m masker) maskObject(obj map[string]any) {
	if obj["kind"] == "Secret" {
		for _, field := range []string{"data", "stringData"} {
			switch values := obj[field].(type) {
			case nil:
			case map[string]any:
				for k, v := range values {
					values[k] = m.mask(field+"."+k, v)
				}
			default:
				obj[field] = m.mask(field, values)
			}
		}
		// kubectl keeps a copy of the whole object, values included, here.
		const applied = "kubectl.kubernetes.io/last-applied-configuration"
		metadata, _ := obj["metadata"].(map[string]any)
		if annotations, ok := metadata["annotations"].(map[string]any); ok && annotations[applied] != nil {
			annotations[applied] = m.mask(applied, annotations[applied])
		}
	}
	m.maskNested(obj)
}

// maskNested covers credentials outside a Secret that a line of text does not
// give away: an environment variable, whose name is on another line, and a
// private key, which spans lines.
func (m masker) maskNested(node any) {
	switch n := node.(type) {
	case []any:
		for _, v := range n {
			m.maskNested(v)
		}
	case map[string]any:
		if name, ok := n["name"].(string); ok && n["value"] != nil && redact.Secrets(name+"=x") != name+"=x" {
			n["value"] = m.mask(name, n["value"])
		}
		for k, v := range n {
			if s, ok := v.(string); ok && strings.Contains(s, "PRIVATE KEY-----") {
				n[k] = m.mask(k, s)
				continue
			}
			m.maskNested(v)
		}
	}
}

// showsColor reports whether a person sees what is written to out: in a terminal,
// or in the log of a CI system, which is a pipe that shows colors.
func showsColor(out *os.File) bool {
	if term.IsTerminal(int(out.Fd())) {
		return true
	}
	info, err := out.Stat()
	return err == nil && !info.Mode().IsRegular() && os.Getenv("CI") != ""
}

// PrintDiff shows the report to a person.
func PrintDiff(r *DiffReport) {
	if !showsColor(os.Stdout) {
		pterm.DisableStyling() // a saved diff should be plain text
	}
	if len(r.OutdatedCRDs) > 0 {
		defer warnCRDs(crdWarning(r.OutdatedCRDs))
	}
	if !r.HasChanges {
		pterm.Success.Printfln("No changes. Release %s in namespace %s already matches the chart.", r.Release, r.Namespace)
		return
	}
	verbs := map[string]string{diffAdd: "will be added", diffChange: "will be changed", diffRemove: "will be removed"}
	for _, c := range r.Changes {
		where := "cluster-wide"
		if c.Namespace != "" {
			where = "namespace " + c.Namespace
		}
		pterm.Println(pterm.Bold.Sprintf("%s/%s (%s) %s", c.Kind, c.Name, where, verbs[c.Action]))
		for line := range strings.Lines(c.text) {
			line = strings.TrimSuffix(line, "\n")
			switch line[:min(1, len(line))] {
			case "+":
				line = pterm.Green(line)
			case "-":
				line = pterm.Red(line)
			case "@":
				line = pterm.Cyan(line)
			}
			pterm.Println(line)
		}
		pterm.Println()
	}
	pterm.Info.Println(r.Summary.String())
}

func (s DiffSummary) String() string {
	return fmt.Sprintf("%d to add, %d to change, %d to remove", s.Add, s.Change, s.Remove)
}

// PublishDiffSummary adds the changed objects to the CI job summary.
func PublishDiffSummary(r *DiffReport) {
	if ci.SummaryEnabled() {
		ci.Summary(diffSummary(r))
	}
}

// diffSummary names objects only. Diffs stay in the log.
func diffSummary(r *DiffReport) string {
	target := fmt.Sprintf("**Release:** `%s`  **Namespace:** `%s`\n", r.Release, r.Namespace)
	if len(r.OutdatedCRDs) > 0 {
		target += "\n⚠️ " + crdWarning(r.OutdatedCRDs) + "\n"
	}
	if !r.HasChanges {
		return "## ✅ Helm diff: no changes\n\n" + target
	}
	icon := "📝"
	if r.Summary.Remove > 0 {
		icon = "⚠️"
	}
	const maxRows = 100
	shown := r.Changes[:min(maxRows, len(r.Changes))]
	rows := make([][]string, 0, len(shown))
	for _, c := range shown {
		rows = append(rows, []string{c.Action, "`" + c.Kind + "/" + c.Name + "`", c.Namespace})
	}
	out := fmt.Sprintf("## %s Helm diff: %s\n\n%s\n%s", icon, r.Summary, target,
		ci.Table([]string{"Action", "Object", "Namespace"}, rows))
	if left := len(r.Changes) - len(shown); left > 0 {
		out += fmt.Sprintf("\n%d more changes are in the log.\n", left)
	}
	return out
}
