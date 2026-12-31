package helm

import (
	"context"
	"errors"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestImagesInUse(t *testing.T) {
	spec := func(image string) corev1.PodSpec {
		return corev1.PodSpec{Containers: []corev1.Container{{Image: image}}}
	}
	template := func(image string) corev1.PodTemplateSpec { return corev1.PodTemplateSpec{Spec: spec(image)} }
	meta := metav1.ObjectMeta{Name: "x", Namespace: "a"}
	pod := &corev1.Pod{ObjectMeta: meta, Spec: spec("pod")}
	pod.Spec.InitContainers = []corev1.Container{{Image: "init"}}
	pod.Spec.EphemeralContainers = []corev1.EphemeralContainer{{EphemeralContainerCommon: corev1.EphemeralContainerCommon{Image: "debug"}}}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{ImageID: "pod@sha256:1"}}

	client := fake.NewClientset(pod,
		&appsv1.Deployment{ObjectMeta: meta, Spec: appsv1.DeploymentSpec{Template: template("deployment")}},
		&appsv1.ReplicaSet{ObjectMeta: meta, Spec: appsv1.ReplicaSetSpec{Template: template("earlier")}},
		&appsv1.StatefulSet{ObjectMeta: meta, Spec: appsv1.StatefulSetSpec{Template: template("stateful")}},
		&appsv1.DaemonSet{ObjectMeta: meta, Spec: appsv1.DaemonSetSpec{Template: template("daemon")}},
		&batchv1.Job{ObjectMeta: meta, Spec: batchv1.JobSpec{Template: template("job")}},
		&batchv1.CronJob{ObjectMeta: meta, Spec: batchv1.CronJobSpec{JobTemplate: batchv1.JobTemplateSpec{Spec: batchv1.JobSpec{Template: template("cron")}}}},
	)
	got, err := imagesInUse(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"pod", "init", "debug", "pod@sha256:1", "deployment", "earlier", "stateful", "daemon", "job", "cron"} {
		if !slices.Contains(got, want) {
			t.Errorf("%s is missing in %v", want, got)
		}
	}

	// A partial answer would let an image that is in use be deleted.
	for _, kind := range []string{"pods", "deployments", "replicasets", "statefulsets", "daemonsets", "jobs", "cronjobs"} {
		client := fake.NewClientset()
		client.PrependReactor("list", kind, func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("forbidden")
		})
		if _, err := imagesInUse(context.Background(), client); err == nil {
			t.Errorf("an error for %s was ignored", kind)
		}
	}
}
