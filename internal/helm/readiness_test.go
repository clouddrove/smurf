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
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "ns", Labels: labels},
		Status:     corev1.PodStatus{Phase: phase, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: ready}}},
	}
}

func TestCheckRelease(t *testing.T) {
	web := map[string]string{"app": "web"}
	quota := appsv1.DeploymentCondition{Type: appsv1.DeploymentReplicaFailure, Status: corev1.ConditionTrue, Message: "exceeded quota"}
	stopping := testPod("web-old", web, corev1.PodFailed, corev1.ConditionFalse)
	stopping.DeletionTimestamp = &metav1.Time{}
	stopping.Finalizers = []string{"test/keep"}
	const job = "apiVersion: batch/v1\nkind: Job\nmetadata: {name: migrate}\n"

	for name, c := range map[string]struct {
		manifest string
		objects  []runtime.Object
		waiting  string
		err      string
	}{
		"ready without the label":     {deploymentManifest, []runtime.Object{testDeployment(1, 1), testPod("web-1", web, corev1.PodRunning, corev1.ConditionTrue)}, "", ""},
		"a quota blocks the new pods": {deploymentManifest, []runtime.Object{testDeployment(0, 1, quota), testPod("web-0", web, corev1.PodRunning, corev1.ConditionTrue)}, "exceeded quota", ""},
		"pod not ready":               {deploymentManifest, []runtime.Object{testDeployment(1, 1), testPod("web-1", web, corev1.PodRunning, corev1.ConditionFalse)}, "not every pod", ""},
		"pod failed":                  {deploymentManifest, []runtime.Object{testDeployment(1, 0), testPod("web-1", web, corev1.PodFailed, corev1.ConditionFalse)}, "", "web-1 failed"},
		"old pod shutting down":       {deploymentManifest, []runtime.Object{testDeployment(1, 1), testPod("web-1", web, corev1.PodRunning, corev1.ConditionTrue), stopping}, "", ""},
		"missing deployment":          {deploymentManifest, nil, "not found", ""},
		"nothing that starts pods":    {"apiVersion: v1\nkind: ConfigMap\nmetadata: {name: settings}\n", nil, "", ""},
		"finished job":                {job, []runtime.Object{testPod("migrate-1", map[string]string{"job-name": "migrate"}, corev1.PodSucceeded, corev1.ConditionFalse)}, "", ""},
		"failed job": {job, []runtime.Object{&batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{Name: "migrate", Namespace: "ns"},
			Status:     batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Message: "too many retries"}}},
		}}, "", "too many retries"},
	} {
		t.Run(name, func(t *testing.T) {
			rel := &release.Release{Name: "api", Namespace: "ns", Manifest: c.manifest}
			workloads, err := releaseWorkloads(rel.Manifest, rel.Namespace)
			if err != nil {
				t.Fatal(err)
			}
			waiting, _, err := checkRelease(t.Context(), fake.NewSimpleClientset(c.objects...), workloads, rel, true)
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
