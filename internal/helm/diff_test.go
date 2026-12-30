package helm

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/common"
	kubefake "helm.sh/helm/v4/pkg/kube/fake"
	rcommon "helm.sh/helm/v4/pkg/release/common"
	release "helm.sh/helm/v4/pkg/release/v1"
	"helm.sh/helm/v4/pkg/storage"
	"helm.sh/helm/v4/pkg/storage/driver"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/clouddrove/smurf/internal/result"
)

func compare(t *testing.T, before, after string) *DiffReport {
	t.Helper()
	r, err := compareManifests(before, after, "prod", func(gvk schema.GroupVersionKind) bool { return gvk.Kind == "ClusterRole" })
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func configMap(name, value string) string {
	return "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: " + name + "\ndata:\n  key: " + value + "\n"
}

// everything returns all text a report can produce: JSON, terminal and summary.
func everything(t *testing.T, r *DiffReport) string {
	t.Helper()
	var b strings.Builder
	if err := result.Write(&b, result.New("selm diff", r, nil)); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Changes {
		b.WriteString(c.text) // what PrintDiff prints
	}
	b.WriteString(diffSummary(r))
	return b.String()
}

func TestCompareManifests(t *testing.T) {
	before := strings.Join([]string{configMap("same", "1"), configMap("changed", "old"), configMap("gone", "1")}, "---\n")
	after := strings.Join([]string{"# a comment only\n", configMap("new", "1"), configMap("changed", "new"),
		"metadata: {name: same}\ndata: {key: 1}\nkind: ConfigMap\napiVersion: v1\n"}, "---\n")

	r := compare(t, before, after)
	if want := (DiffSummary{Add: 1, Change: 1, Remove: 1}); r.Summary != want || !r.HasChanges {
		t.Errorf("summary = %+v, want %+v", r.Summary, want)
	}
	var got []string
	for _, c := range r.Changes {
		got = append(got, c.Action+" "+c.Kind+"/"+c.Name+" "+c.Namespace)
		if (c.Diff != "") != (c.Action == diffChange) || c.text == "" {
			t.Errorf("%s: diff %q, text %q", c.Name, c.Diff, c.text)
		}
	}
	if want := "remove ConfigMap/gone prod,change ConfigMap/changed prod,add ConfigMap/new prod"; strings.Join(got, ",") != want {
		t.Errorf("changes = %s, want %s", strings.Join(got, ","), want)
	}
	if d := r.Changes[1].Diff; !strings.Contains(d, "-  key: old\n+  key: new\n") {
		t.Errorf("diff = %q", d)
	}
}

func TestCompareManifests_OrderAndIdentity(t *testing.T) {
	a, b := configMap("a", "1"), configMap("b", "2")
	if r := compare(t, a+"---\n"+b, b+"---\n"+a); r.HasChanges || r.Changes == nil {
		t.Errorf("order alone was reported as a change: %+v", r)
	}
	// A newer API version of the same object is a change, not a replacement.
	r := compare(t, "apiVersion: apps/v1beta1\nkind: Deployment\nmetadata: {name: x}\n", "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: x}\n")
	if want := (DiffSummary{Change: 1}); r.Summary != want {
		t.Errorf("summary = %+v, want %+v", r.Summary, want)
	}
	// Naming the release namespace does not make it a different object.
	r = compare(t, a, strings.Replace(a, "name: a", "name: a\n  namespace: prod", 1))
	if want := (DiffSummary{Change: 1}); r.Summary != want {
		t.Errorf("summary = %+v, want %+v", r.Summary, want)
	}
	r = compare(t, "", "apiVersion: rbac.authorization.k8s.io/v1\nkind: ClusterRole\nmetadata: {name: x}\n")
	if r.Changes[0].Namespace != "" {
		t.Errorf("a cluster-wide object was given namespace %q", r.Changes[0].Namespace)
	}
	if _, err := compareManifests("a: [", "", "prod", nil); err == nil {
		t.Error("a broken manifest was accepted")
	}
}

func TestDiffNeverShowsSecretValues(t *testing.T) {
	const before = `apiVersion: v1
kind: Secret
metadata:
  name: s
  annotations: {kubectl.kubernetes.io/last-applied-configuration: '{"data":{"kept":"hunter-applied"}}'}
data: {kept: hunter-same, changed: hunter-old, removed: hunter-gone}
stringData: {plain: hunter-plain-old, plainRemoved: hunter-plain-gone}
---
apiVersion: v1
kind: Secret
metadata: {name: only-before}
data: {k: hunter-only-before}
---
apiVersion: v1
kind: SecretList
items:
- {apiVersion: v1, kind: Secret, metadata: {name: listed}, stringData: {k: hunter-listed-old}}
---
apiVersion: v1
kind: Pod
metadata: {name: p}
spec:
  containers:
  - env:
    - {name: DB_PASSWORD, value: hunter-env-old}
    - {name: LOG_LEVEL, value: info}
`
	const after = `apiVersion: v1
kind: Secret
metadata: {name: s}
data: {kept: hunter-same, changed: hunter-new, added: hunter-added}
stringData: {plain: hunter-plain-new, plainAdded: "hunter-multi\nhunter-line"}
---
apiVersion: v1
kind: Secret
metadata: {name: only-after}
data: hunter-not-a-map
stringData: {k: hunter-only-after}
---
apiVersion: v1
kind: List
items:
- {apiVersion: v1, kind: Secret, metadata: {name: listed}, stringData: {k: hunter-listed-new}}
---
apiVersion: v1
kind: Pod
metadata: {name: p}
spec:
  containers:
  - env:
    - {name: DB_PASSWORD, value: hunter-env-new}
    - {name: LOG_LEVEL, value: debug}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: c}
data:
  key.pem: "-----BEGIN PRIVATE KEY-----\nhunter-pem\n-----END PRIVATE KEY-----\n"
  app.properties: "db.password=hunter-props\n"
`
	r := compare(t, before, after)
	out := everything(t, r)
	if strings.Contains(out, "hunter") {
		t.Fatalf("a secret value was shown:\n%s", out)
	}
	var diff, pod string
	for _, c := range r.Changes {
		switch c.Name {
		case "s":
			diff = c.Diff
		case "p":
			pod = c.Diff
		}
	}
	for _, want := range []string{
		"+  added: REDACTED (value 1)\n",
		"-  changed: REDACTED (value 1)\n",
		"+  changed: REDACTED (value 2)\n",
		"   kept: REDACTED (value 1)\n",
		"-  removed: REDACTED (value 1)\n",
		"-  plain: REDACTED (value 1)\n",
		"-  plainRemoved: REDACTED (value 1)\n",
		"+  plain: REDACTED (value 2)\n",
		"+  plainAdded: REDACTED (value 1)\n",
	} {
		if !strings.Contains(diff, want) {
			t.Errorf("missing %q in:\n%s", want, diff)
		}
	}
	if !strings.Contains(pod, "+      value: REDACTED (value 2)\n") || !strings.Contains(pod, "+      value: debug\n") {
		t.Errorf("pod diff:\n%s", pod)
	}
}

func TestDiffSummary(t *testing.T) {
	if got := diffSummary(&DiffReport{Release: "r", Namespace: "prod"}); !strings.Contains(got, "no changes") {
		t.Errorf("got %q", got)
	}
	got := diffSummary(compare(t, configMap("gone", "value-old")+"---\n"+configMap("c", "value-old"), configMap("c", "value-new")+"---\n"+configMap("new", "value-new")))
	if !strings.Contains(got, "1 to add, 1 to change, 1 to remove") || strings.Contains(got, "value-") {
		t.Errorf("got %s", got)
	}
	gone, changed, added := strings.Index(got, "| remove |"), strings.Index(got, "| change |"), strings.Index(got, "| add |")
	if gone < 0 || gone > changed || changed > added {
		t.Errorf("removals should come first:\n%s", got)
	}
}

func TestDiffRelease(t *testing.T) {
	mem := driver.NewMemory()
	mem.SetNamespace("prod")
	cfg := action.NewConfiguration()
	cfg.Releases = storage.Init(mem)
	cfg.KubeClient = &kubefake.PrintingKubeClient{Out: io.Discard}
	cfg.Capabilities = common.DefaultCapabilities

	dir := t.TempDir()
	write(t, filepath.Join(dir, "Chart.yaml"), "apiVersion: v2\nname: c\nversion: 0.1.0\n")
	write(t, filepath.Join(dir, "values.yaml"), "v: default\n")
	write(t, filepath.Join(dir, "templates/x.yaml"), configMap("{{ .Release.Name }}", "{{ .Values.v }}"))
	diff := func(set ...string) (*DiffReport, error) {
		return diffRelease(context.Background(), cfg, DiffOptions{Release: "r", Chart: dir, Namespace: "prod", Set: set})
	}
	check := func(want DiffSummary, set ...string) {
		t.Helper()
		r, err := diff(set...)
		if err != nil {
			t.Fatal(err)
		}
		if r.Summary != want || r.Release != "r" || r.Namespace != "prod" {
			b, _ := json.Marshal(r)
			t.Errorf("want %+v, got %s", want, b)
		}
	}
	store := func(version int, status rcommon.Status, value string) {
		t.Helper()
		if err := cfg.Releases.Create(&release.Release{
			Name: "r", Namespace: "prod", Version: version, Manifest: configMap("r", value),
			Info: &release.Info{Status: status}, Config: map[string]any{"v": value},
		}); err != nil {
			t.Fatal(err)
		}
	}

	check(DiffSummary{Add: 1}) // no such release
	store(1, rcommon.StatusDeployed, "one")
	check(DiffSummary{}, "v=one")
	check(DiffSummary{}) // like an upgrade, no values means the previous ones
	check(DiffSummary{Change: 1}, "v=two")
	store(2, rcommon.StatusFailed, "two")
	check(DiffSummary{}, "v=one") // still compared with the deployed revision
	store(3, rcommon.StatusPendingUpgrade, "three")
	if _, err := diff(); err == nil {
		t.Error("an upgrade in progress should be an error, as it is for the upgrade")
	}
	if h, err := cfg.Releases.History("r"); err != nil || len(h) != 3 {
		t.Errorf("the diff wrote to the release history: %d revisions, %v", len(h), err)
	}
}
