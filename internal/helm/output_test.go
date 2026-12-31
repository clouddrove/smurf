package helm

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/pterm/pterm"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	release "helm.sh/helm/v4/pkg/release/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

var updateOutput = flag.Bool("update", false, "rewrite the expected output in testdata")

// useFakeCluster replaces the cluster of the process. The kubeconfig leads
// nowhere, so that a test can never reach the real cluster of a developer.
func useFakeCluster(t *testing.T, objects ...runtime.Object) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(config, []byte(`{"apiVersion":"v1","kind":"Config","current-context":"none",
"contexts":[{"name":"none","context":{"cluster":"none","user":"none"}}],"users":[{"name":"none","user":{}}],
"clusters":[{"name":"none","cluster":{"server":"http://127.0.0.1:1"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldConfig, oldContext := settings.KubeConfig, settings.KubeContext
	settings.KubeConfig, settings.KubeContext = config, "none"
	kubeClientOnce.Do(func() {}) // so that nothing replaces the fake
	oldClient, oldErr := kubeClientset, kubeClientErr
	kubeClientset, kubeClientErr = fake.NewClientset(objects...), nil
	t.Cleanup(func() {
		settings.KubeConfig, settings.KubeContext = oldConfig, oldContext
		kubeClientset, kubeClientErr = oldClient, oldErr
	})
}

func printed(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	pterm.SetDefaultOutput(w)
	pterm.DisableStyling()
	done := make(chan string)
	go func() {
		out, _ := io.ReadAll(r)
		done <- string(out)
	}()
	defer func() {
		os.Stdout, os.Stderr = old, oldErr
		pterm.SetDefaultOutput(old)
		pterm.EnableStyling()
	}()
	func() {
		defer func() { _ = w.Close() }()
		fn()
	}()
	return <-done
}

func wantOutput(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".txt")
	if *updateOutput {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path) // #nosec G304 -- a file of this test
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the output differs from %s, use -update if that is intended:\n%s", path, got)
	}
}

// clusterObjects is a release with one resource of every kind, a healthy pod, a
// pod that crashes and a pod whose image does not exist.
func clusterObjects() []runtime.Object {
	meta := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: "shop", Labels: map[string]string{"app.kubernetes.io/instance": "web"}}
	}
	two := int32(2)
	start := metav1.NewTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	pod := func(name string, phase corev1.PodPhase, ready corev1.ConditionStatus, cs ...corev1.ContainerStatus) *corev1.Pod {
		p := &corev1.Pod{ObjectMeta: meta(name), Spec: corev1.PodSpec{NodeName: "node-1"}, Status: corev1.PodStatus{
			Phase: phase, PodIP: "10.0.0.1", StartTime: &start, ContainerStatuses: cs,
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: ready}},
		}}
		for _, c := range cs {
			p.Spec.Containers = append(p.Spec.Containers, corev1.Container{Name: c.Name, Image: c.Image})
		}
		return p
	}
	dep := func(name string) *appsv1.Deployment {
		return &appsv1.Deployment{ObjectMeta: meta(name), Spec: appsv1.DeploymentSpec{Replicas: &two}, Status: appsv1.DeploymentStatus{
			Replicas: 2, ReadyReplicas: 1, UpdatedReplicas: 2, AvailableReplicas: 1,
			Conditions: []appsv1.DeploymentCondition{{Type: "Available", Status: "False", Reason: "Unavailable", Message: "not enough pods"}},
		}}
	}
	return []runtime.Object{
		dep("api"), dep("web"),
		&appsv1.ReplicaSet{ObjectMeta: meta("web-1"), Spec: appsv1.ReplicaSetSpec{Replicas: &two}, Status: appsv1.ReplicaSetStatus{Replicas: 2, ReadyReplicas: 1}},
		&appsv1.StatefulSet{ObjectMeta: meta("db"), Spec: appsv1.StatefulSetSpec{Replicas: &two}, Status: appsv1.StatefulSetStatus{CurrentReplicas: 2, ReadyReplicas: 1}},
		&appsv1.DaemonSet{ObjectMeta: meta("agent"), Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 5, CurrentNumberScheduled: 4, NumberReady: 3, UpdatedNumberScheduled: 2, NumberAvailable: 1}},
		pod("web-1-ok", corev1.PodRunning, corev1.ConditionTrue, corev1.ContainerStatus{Name: "app", Image: "app:v1", Ready: true,
			State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: start}}}),
		pod("web-1-crash", corev1.PodRunning, corev1.ConditionFalse,
			corev1.ContainerStatus{Name: "app", Image: "app:v1", RestartCount: 4,
				State:                corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "back-off 5m0s restarting failed container app in pod web-1-crash, which is a long message"}},
				LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1}}},
			corev1.ContainerStatus{Name: "proxy", Image: "proxy:v1", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Error", Message: "no config", ExitCode: 2}}}),
		pod("api-1-pull", corev1.PodPending, corev1.ConditionFalse, corev1.ContainerStatus{Name: "app", Image: "app:missing",
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff", Message: "not found"}}}),
		&corev1.Service{ObjectMeta: meta("web"), Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeLoadBalancer, ClusterIP: "10.1.1.1",
			Ports: []corev1.ServicePort{{Name: "http", Port: 80, NodePort: 30080, Protocol: "TCP", TargetPort: intstr.FromInt32(8080)}, {Port: 81, Protocol: "TCP"}}}},
		&corev1.Service{ObjectMeta: meta("web-headless"), Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP}},
		&corev1.ServiceAccount{ObjectMeta: meta("web"), Secrets: []corev1.ObjectReference{{Name: "token"}}},
		&corev1.ConfigMap{ObjectMeta: meta("settings"), Data: map[string]string{"a": "b"}},
		&corev1.ConfigMap{ObjectMeta: meta("settings-2")},
		&corev1.Secret{ObjectMeta: meta("login"), Type: "Opaque", Data: map[string][]byte{"password": []byte("hidden")}},
		&corev1.Secret{ObjectMeta: meta("login-2"), Type: "Opaque"},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "shop"}, Status: corev1.NamespaceStatus{Phase: "Active"}},
		&networkingv1.Ingress{ObjectMeta: meta("web"), Spec: networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{{Host: "a.example.com"}, {Host: "b.example.com"}}},
			Status: networkingv1.IngressStatus{LoadBalancer: networkingv1.IngressLoadBalancerStatus{Ingress: []networkingv1.IngressLoadBalancerIngress{{IP: "1.2.3.4"}, {Hostname: "lb"}}}}},
		&networkingv1.Ingress{ObjectMeta: meta("web-2")},
		&corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "e1", Namespace: "shop"}, Type: "Warning", Reason: "BackOff", Message: "restarting"},
	}
}

func testRelease() *release.Release {
	manifest := ""
	for _, r := range [][2]string{{"Deployment", "web"}, {"ReplicaSet", "web-1"}, {"StatefulSet", "db"}, {"DaemonSet", "agent"},
		{"Pod", "web-1-crash"}, {"Service", "web"}, {"Service", "web-headless"}, {"ServiceAccount", "web"}, {"ConfigMap", "settings"},
		{"Secret", "login"}, {"Namespace", "shop"}, {"Ingress", "web"}, {"Deployment", "gone"}} {
		manifest += "---\nkind: " + r[0] + "\nmetadata:\n  name: " + r[1] + "\n"
	}
	return &release.Release{Name: "web", Namespace: "shop", Version: 3, Manifest: manifest,
		Info: &release.Info{Status: "deployed"}, Chart: &chart.Chart{Metadata: &chart.Metadata{Name: "web", Version: "1.0.0"}}}
}

func TestPrintedOutput(t *testing.T) {
	useFakeCluster(t, clusterObjects()...)
	client, _ := getKubeClient()
	for name, fn := range map[string]func(){
		"release": func() { printRelease(client, testRelease()) },
		"failure": func() { printUnreadyPods(os.Stdout, "shop", "web", nil) },
		"failure-after-rollback": func() {
			gone := clusterObjects()[6].(*corev1.Pod)
			gone.Name = "web-2-gone"
			recovered := gone.DeepCopy()
			recovered.Name = "web-1-ok"
			printUnreadyPods(os.Stdout, "shop", "web", &upgradePodMonitor{
				snapshots:   map[string]*corev1.Pod{gone.Name: gone, recovered.Name: recovered},
				diagnostics: map[string]*cachedPodDiagnostics{gone.Name: {previous: map[string]string{"app": "no database\n"}}},
			})
		},
	} {
		t.Run(name, func(t *testing.T) { wantOutput(t, name, printed(t, fn)) })
	}
}

// A StatefulSet and a pod that waits for a node were once reported as ready.
func TestNotReady(t *testing.T) {
	useFakeCluster(t, append(clusterObjects(), &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "waits", Namespace: "shop", Labels: map[string]string{"app.kubernetes.io/instance": "web"}},
		Status:     corev1.PodStatus{Phase: corev1.PodPending},
	})...)
	client, _ := getKubeClient()
	rel := testRelease()
	rel.Manifest = "apiVersion: apps/v1\nkind: StatefulSet\nmetadata: {name: db}\nspec: {selector: {matchLabels: {app: db}}}\n"
	got, err := notReady(t.Context(), client, rel)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Pod/api-1-pull (ImagePullBackOff)", "Pod/waits (Pending)", "Pod/web-1-crash (Running:CrashLoopBackOff)", "StatefulSet/db (0/2 updated)"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	printed(t, func() { printRelease(client, rel) }) // must not crash on the waiting pod
}

// The pod is ready at first, and has crashed a moment later.
func TestReadyMustLast(t *testing.T) {
	manifest := "apiVersion: v1\nkind: Pod\nmetadata: {name: web-1-ok}\n"
	rel := &release.Release{Name: "other", Namespace: "shop", Manifest: manifest}
	healthy := clusterObjects()[5].(*corev1.Pod)
	defer func(old time.Duration) { settleTime = old }(settleTime)
	settleTime = 1500 * time.Millisecond

	useFakeCluster(t, healthy)
	if err := verifyFinalReadiness(rel, time.Second, nil, false); err != nil {
		t.Errorf("a pod that stays ready: %v", err)
	}
	client, _ := getKubeClient()
	time.AfterFunc(500*time.Millisecond, func() {
		crashed := healthy.DeepCopy()
		crashed.Status = clusterObjects()[6].(*corev1.Pod).Status
		_, _ = client.CoreV1().Pods("shop").UpdateStatus(t.Context(), crashed, metav1.UpdateOptions{})
	})
	if err := verifyFinalReadiness(rel, time.Second, nil, false); err == nil {
		t.Error("a pod that crashed right after it was ready counts as healthy")
	}
}

func TestDescribeUnreadyPodsGroupsTheSameCause(t *testing.T) {
	a, b := clusterObjects()[7].(*corev1.Pod), clusterObjects()[7].(*corev1.Pod)
	a.Name, b.Name = "web-a", "web-b"
	if got := describeUnreadyPods(nil, []corev1.Pod{*a, *b}); got != "web-a and 1 more (ImagePullBackOff)" {
		t.Error(got)
	}
}
