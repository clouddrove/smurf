package helm

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/common"
	"helm.sh/helm/v4/pkg/cli"
	kubefake "helm.sh/helm/v4/pkg/kube/fake"
	"helm.sh/helm/v4/pkg/storage"
	"helm.sh/helm/v4/pkg/storage/driver"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// useFakeHelm runs the real Helm code against storage in memory and a cluster
// that accepts everything. The pods are those of useFakeCluster.
func useFakeHelm(t *testing.T, objects ...runtime.Object) {
	t.Helper()
	useFakeCluster(t, objects...)
	oldSettle, oldConnect := settleTime, connect
	settleTime = 0
	releases := storage.Init(driver.NewMemory())
	connect = func(cfg *action.Configuration, _ *cli.EnvSettings, namespace string) error {
		releases.Driver.(*driver.Memory).SetNamespace(namespace)
		cfg.Releases = releases
		cfg.KubeClient = &kubefake.PrintingKubeClient{Out: io.Discard}
		cfg.Capabilities = common.DefaultCapabilities
		return nil
	}
	t.Cleanup(func() { settleTime, connect = oldSettle, oldConnect })
}

func testChart(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"Chart.yaml":  "apiVersion: v2\nname: web\nversion: 1.2.3\n",
		"values.yaml": "replicas: 1\ntag: v1\n",
		"templates/deployment.yaml": "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: web}\nspec:\n  replicas: {{ .Values.replicas }}\n" +
			"  selector: {matchLabels: {app: web}}\n  template:\n    metadata: {labels: {app: web}}\n    spec: {containers: [{name: app, image: \"app:{{ .Values.tag }}\"}]}\n",
		"templates/NOTES.txt": "Open http://web\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func webDeployment(ready int32) *appsv1.Deployment {
	one := int32(1)
	labels := map[string]string{"app": "web"}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop"},
		Spec:       appsv1.DeploymentSpec{Replicas: &one, Selector: &metav1.LabelSelector{MatchLabels: labels}},
		Status:     appsv1.DeploymentStatus{Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: ready, AvailableReplicas: ready},
	}
}

func webPod(status corev1.PodStatus) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "web-1", Namespace: "shop", Labels: map[string]string{"app": "web"}}, Status: status}
}

func upgrade(chart string, set ...string) error {
	return HelmUpgrade("web", chart, "shop", set, nil, nil, true, false, time.Second, false, "", "", false, 10, false, false, false)
}

// mustPrint runs a command that has to work, and checks what it prints.
func mustPrint(t *testing.T, run func() error, want ...string) string {
	t.Helper()
	var err error
	out := printed(t, func() { err = run() })
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("the output lacks %q:\n%s", w, out)
		}
	}
	return out
}

func TestReleaseLifecycle(t *testing.T) {
	useFakeHelm(t, webDeployment(1), webPod(corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}))
	chart := testChart(t)

	if err := upgrade(chart); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("upgrade without a release: %v", err)
	}
	mustPrint(t, func() error {
		return HelmInstall("web", chart, "shop", nil, time.Second, false, false, nil, nil, "", "", false, false)
	}, "web is installed and healthy", "web-1", "1/1")
	if exists, err := HelmReleaseExists("web", "shop", false); err != nil || !exists {
		t.Errorf("HelmReleaseExists = %v, %v", exists, err)
	}
	mustPrint(t, func() error { return upgrade(chart, "tag=v2") }, "web revision 2 is healthy")

	mustPrint(t, func() error { return HelmStatus("web", "shop", "table", false) }, "revision 2", "Open http://web", "web is ready")
	mustPrint(t, func() error { return HelmStatus("web", "shop", "yaml", false) }, "all_resources_ready: true")
	mustPrint(t, func() error { _, err := ListReleases("shop", "table", false); return err }, "web", "deployed")
	mustPrint(t, func() error { return HelmHistory("web", "shop", 10, "table", false) }, "superseded", "deployed")
	for name, run := range map[string]func() error{
		"status":  func() error { return HelmStatus("web", "shop", "json", false) },
		"list":    func() error { _, err := ListReleases("shop", "json", false); return err },
		"history": func() error { return HelmHistory("web", "shop", 10, "json", false) },
	} {
		if out := mustPrint(t, run); !json.Valid([]byte(out)) {
			t.Errorf("%s -o json does not print JSON:\n%s", name, out)
		}
	}

	mustPrint(t, func() error {
		return HelmRollback("web", 1, RollbackOptions{Namespace: "shop", Timeout: 1}, 10, false)
	})
	mustPrint(t, func() error { return HelmStatus("web", "shop", "table", false) }, "revision 3")
	mustPrint(t, func() error { return HelmUninstall(UninstallOptions{ReleaseName: "web", Namespace: "shop"}, false) })
	if exists, err := HelmReleaseExists("web", "shop", false); err != nil || exists {
		t.Errorf("after uninstall, HelmReleaseExists = %v, %v", exists, err)
	}
}

func TestFailedRelease(t *testing.T) {
	useFakeHelm(t, webDeployment(0), webPod(corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{
		Name: "app", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff", Message: "not found"}},
	}}}))
	chart := testChart(t)

	var err error
	out := printed(t, func() {
		err = HelmInstall("web", chart, "shop", nil, time.Second, false, false, nil, nil, "", "", false, false)
	})
	if err == nil || !strings.Contains(err.Error(), "web-1") {
		t.Errorf("the error does not name the pod: %v", err)
	}
	if strings.Contains(out, "healthy in namespace") || strings.Count(out, "✗ Pod web-1") != 1 {
		t.Errorf("the pod has to be reported once, and no success:\n%s", out)
	}
	printed(t, func() { err = upgrade(chart, "tag=v2") })
	if err == nil || !strings.Contains(err.Error(), "upgrade failed") {
		t.Errorf("upgrade: %v", err)
	}
	mustPrint(t, func() error { return HelmStatus("web", "shop", "table", false) }, "web is not ready", "Deployment/web", "Pod/web-1")
	mustPrint(t, func() error { return HelmStatus("web", "shop", "json", false) }, `"all_resources_ready": false`)
}

// People pass passwords with --set, and CI logs are read by many.
func TestDebugHidesSetValues(t *testing.T) {
	useFakeHelm(t, webDeployment(1))
	chart := testChart(t)
	pterm.EnableDebugMessages()
	defer pterm.DisableDebugMessages()
	out := mustPrint(t, func() error {
		set, literal := []string{"password=hunter2secret"}, []string{"token=hunter2secret"}
		if err := HelmInstall("web", chart, "shop", nil, time.Second, false, true, set, literal, "", "", false, false); err != nil {
			return err
		}
		return HelmUpgrade("web", chart, "shop", set, nil, literal, false, false, time.Second, true, "", "", false, 10, false, false, false)
	}, "password", "token")
	if strings.Contains(out, "hunter2secret") {
		t.Errorf("a value of --set is in the debug output:\n%s", out)
	}
}

func TestProvision(t *testing.T) {
	useFakeHelm(t, webDeployment(1))
	chart := testChart(t)
	provision := func() error { return HelmProvision("web", chart, "shop", nil, false) }
	mustPrint(t, provision, "web is installed and healthy")
	if out := mustPrint(t, provision, "web revision 2 is healthy"); strings.Contains(out, "kind: Deployment") {
		t.Errorf("the rendered chart can hold secrets and does not belong in the log:\n%s", out)
	}

	if err := os.WriteFile(filepath.Join(chart, "templates", "bad.yaml"), []byte("{{ nofunc }}"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	out := printed(t, func() { err = provision() })
	if err == nil || strings.Contains(out, "Starting upgrade") {
		t.Errorf("a chart that fails lint was deployed: %v\n%s", err, out)
	}
}
