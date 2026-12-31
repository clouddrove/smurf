package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	release "helm.sh/helm/v4/pkg/release/v1"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

// None of these objects has the label app.kubernetes.io/instance.
const deploymentManifest = `apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec: {replicas: 1, selector: {matchLabels: {app: web}}}
`

func testDeployment(updated, ready int32, conditions ...appsv1.DeploymentCondition) *appsv1.Deployment {
	one := int32(1)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "ns", Generation: 2},
		Spec:       appsv1.DeploymentSpec{Replicas: &one},
		Status:     appsv1.DeploymentStatus{ObservedGeneration: 2, UpdatedReplicas: updated, ReadyReplicas: ready, Conditions: conditions},
	}
}

func testPod(name string, labels map[string]string, phase corev1.PodPhase, ready corev1.ConditionStatus) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns", UID: types.UID(name), Labels: labels},
		Status:     corev1.PodStatus{Phase: phase, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: ready}}},
	}
}

func ptr(n int32) *int32 { return &n }

func owned(pod *corev1.Pod) *corev1.Pod {
	yes := true
	pod.OwnerReferences = []metav1.OwnerReference{{Controller: &yes}}
	return pod
}

func badImage(name string) *corev1.Pod {
	pod := testPod(name, map[string]string{"app": "web"}, corev1.PodPending, corev1.ConditionFalse)
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}}}}
	return pod
}

func crashed(times int32) *corev1.Pod {
	pod := testPod("web-1", map[string]string{"app": "web"}, corev1.PodRunning, corev1.ConditionFalse)
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{RestartCount: times, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}
	return pod
}

func testJob(status batchv1.JobStatus) *batchv1.Job {
	return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "migrate", Namespace: "ns"}, Status: status}
}

func testStatefulSet(updated int32, strategy appsv1.StatefulSetUpdateStrategy) *appsv1.StatefulSet {
	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "ns"},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr(2), UpdateStrategy: strategy},
		Status:     appsv1.StatefulSetStatus{ReadyReplicas: 2, UpdatedReplicas: updated},
	}
}

func TestCheckRelease(t *testing.T) {
	web := map[string]string{"app": "web"}
	quota := appsv1.DeploymentCondition{Type: appsv1.DeploymentReplicaFailure, Status: corev1.ConditionTrue, Message: "exceeded quota"}
	stopping := testPod("web-old", web, corev1.PodFailed, corev1.ConditionFalse)
	stopping.DeletionTimestamp = &metav1.Time{}
	stopping.Finalizers = []string{"test/keep"}
	old := badImage("old")
	scaledToZero, paused := testDeployment(0, 0), testDeployment(0, 1)
	scaledToZero.Spec.Replicas, paused.Spec.Paused = ptr(0), true
	statefulSet := strings.Replace(deploymentManifest, "Deployment", "StatefulSet", 1)
	const job = "apiVersion: batch/v1\nkind: Job\nmetadata: {name: migrate}\n"

	for name, c := range map[string]struct {
		manifest string
		objects  []runtime.Object
		waiting  string
		err      string
	}{
		"ready without the label":            {deploymentManifest, []runtime.Object{testDeployment(1, 1), testPod("web-1", web, corev1.PodRunning, corev1.ConditionTrue)}, "", ""},
		"a quota blocks the new pods":        {deploymentManifest, []runtime.Object{testDeployment(0, 1, quota), testPod("web-0", web, corev1.PodRunning, corev1.ConditionTrue)}, "exceeded quota", ""},
		"pod not ready":                      {deploymentManifest, []runtime.Object{testDeployment(1, 1), testPod("web-1", web, corev1.PodRunning, corev1.ConditionFalse)}, "not every pod", ""},
		"image missing":                      {deploymentManifest, []runtime.Object{testDeployment(1, 0), badImage("web-1")}, "", "web-1"},
		"image missing before the upgrade":   {deploymentManifest, []runtime.Object{testDeployment(1, 0), badImage("old")}, "0/1 ready", ""},
		"one early crash":                    {deploymentManifest, []runtime.Object{testDeployment(1, 0), crashed(1)}, "0/1 ready", ""},
		"crash loop":                         {deploymentManifest, []runtime.Object{testDeployment(1, 0), crashed(3)}, "", "web-1"},
		"evicted pod was replaced":           {deploymentManifest, []runtime.Object{testDeployment(1, 1), testPod("web-1", web, corev1.PodRunning, corev1.ConditionTrue), owned(testPod("web-0", web, corev1.PodFailed, corev1.ConditionFalse))}, "", ""},
		"scaled to zero by an autoscaler":    {deploymentManifest, []runtime.Object{scaledToZero}, "", ""},
		"paused":                             {deploymentManifest, []runtime.Object{paused}, "", ""},
		"job removed itself":                 {job, nil, "", ""},
		"job tries again":                    {job, []runtime.Object{testJob(batchv1.JobStatus{Failed: 1}), owned(testPod("migrate-1", map[string]string{"job-name": "migrate"}, corev1.PodFailed, corev1.ConditionFalse))}, "trying again", ""},
		"job succeeded the second time":      {job, []runtime.Object{testJob(batchv1.JobStatus{Failed: 1, Succeeded: 1, Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}), owned(testPod("migrate-1", map[string]string{"job-name": "migrate"}, corev1.PodFailed, corev1.ConditionFalse))}, "", ""},
		"daemon set without a matching node": {strings.Replace(deploymentManifest, "Deployment", "DaemonSet", 1), []runtime.Object{&appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "ns"}}}, "", ""},
		"stateful set half updated":          {statefulSet, []runtime.Object{testStatefulSet(1, appsv1.StatefulSetUpdateStrategy{})}, "1/2 updated", ""},
		"stateful set with a partition":      {statefulSet, []runtime.Object{testStatefulSet(1, appsv1.StatefulSetUpdateStrategy{RollingUpdate: &appsv1.RollingUpdateStatefulSetStrategy{Partition: ptr(1)}})}, "", ""},
		"stateful set updated by hand":       {statefulSet, []runtime.Object{testStatefulSet(0, appsv1.StatefulSetUpdateStrategy{Type: appsv1.OnDeleteStatefulSetStrategyType})}, "", ""},
		"old pod shutting down":              {deploymentManifest, []runtime.Object{testDeployment(1, 1), testPod("web-1", web, corev1.PodRunning, corev1.ConditionTrue), stopping}, "", ""},
		"missing deployment":                 {deploymentManifest, nil, "not found", ""},
		"nothing that starts pods":           {"apiVersion: v1\nkind: ConfigMap\nmetadata: {name: settings}\n", nil, "", ""},
		"finished job":                       {job, []runtime.Object{testPod("migrate-1", map[string]string{"job-name": "migrate"}, corev1.PodSucceeded, corev1.ConditionFalse)}, "", ""},
		"failed job":                         {job, []runtime.Object{testJob(batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Message: "too many retries"}}})}, "", "too many retries"},
	} {
		t.Run(name, func(t *testing.T) {
			rel := &release.Release{Name: "api", Namespace: "ns", Manifest: c.manifest}
			workloads, err := releaseWorkloads(rel.Manifest, rel.Namespace)
			if err != nil {
				t.Fatal(err)
			}
			waiting, _, err := checkRelease(t.Context(), fake.NewClientset(c.objects...), workloads, rel, []corev1.Pod{*old})
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if (waiting == "") != (c.waiting == "") || !strings.Contains(waiting, c.waiting) {
				t.Errorf("waiting = %q, want %q", waiting, c.waiting)
			}
		})
	}
}

// Helm and the checks around it must use one cluster and one namespace.
func TestSettingsChooseClusterAndNamespace(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config")
	const yaml = `apiVersion: v1
kind: Config
current-context: production
clusters:
- {name: production, cluster: {server: https://production.invalid}}
- {name: staging, cluster: {server: https://staging.invalid}}
contexts:
- {name: production, context: {cluster: production, user: u}}
- {name: staging, context: {cluster: staging, user: u}}
users: [{name: u, user: {}}]
`
	if err := os.WriteFile(config, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", config)
	for _, name := range []string{"KUBECONTEXT", "HELM_KUBECONTEXT"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("KUBECONTEXT", "")
			t.Setenv("HELM_KUBECONTEXT", "")
			t.Setenv(name, "staging")
			settings := newSettings()
			if _, err := newActionConfig(settings, "team", false); err != nil {
				t.Fatal(err)
			}
			rest, err := settings.RESTClientGetter().ToRESTConfig()
			if err != nil {
				t.Fatal(err)
			}
			if rest.Host != "https://staging.invalid" || settings.Namespace() != "team" {
				t.Errorf("host %s, namespace %s", rest.Host, settings.Namespace())
			}
		})
	}
}
