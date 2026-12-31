package helm

import (
	"context"
	"fmt"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
)

// ImagesInUse returns the images of all pods in a cluster, and of everything
// that can start pods, such as a CronJob, a Deployment that is scaled to zero or
// its earlier revisions. An empty kubeContext is the current one. It also
// returns the name of the context.
func ImagesInUse(ctx context.Context, kubeContext string) (images []string, name string, err error) {
	s := newSettings()
	if kubeContext != "" {
		s.KubeContext = kubeContext
	}
	name = s.KubeContext
	if name == "" {
		if raw, err := s.RESTClientGetter().ToRawKubeConfigLoader().RawConfig(); err == nil {
			name = raw.CurrentContext
		}
	}
	config, err := s.RESTClientGetter().ToRESTConfig()
	if err != nil {
		return nil, name, err
	}
	client, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, name, err
	}
	images, err = imagesInUse(ctx, client)
	return images, name, err
}

func imagesInUse(ctx context.Context, client kubernetes.Interface) ([]string, error) {
	all := metav1.ListOptions{}
	apps, batch := client.AppsV1(), client.BatchV1()

	pods, err := client.CoreV1().Pods("").List(ctx, all)
	if err != nil {
		return nil, fmt.Errorf("cannot list the pods of all namespaces: %w", err)
	}
	var images []string
	for _, p := range pods.Items {
		images = append(images, specImages(p.Spec)...)
		// The tag can point to another image by now. This is the one that runs.
		for _, c := range slices.Concat(p.Status.InitContainerStatuses, p.Status.ContainerStatuses, p.Status.EphemeralContainerStatuses) {
			images = append(images, c.ImageID)
		}
	}

	for _, workload := range []struct {
		kind string
		list func() (runtime.Object, error)
	}{
		{"deployments", func() (runtime.Object, error) { return apps.Deployments("").List(ctx, all) }},
		{"replica sets", func() (runtime.Object, error) { return apps.ReplicaSets("").List(ctx, all) }},
		{"stateful sets", func() (runtime.Object, error) { return apps.StatefulSets("").List(ctx, all) }},
		{"daemon sets", func() (runtime.Object, error) { return apps.DaemonSets("").List(ctx, all) }},
		{"jobs", func() (runtime.Object, error) { return batch.Jobs("").List(ctx, all) }},
		{"cron jobs", func() (runtime.Object, error) { return batch.CronJobs("").List(ctx, all) }},
	} {
		list, err := workload.list()
		if err == nil {
			err = meta.EachListItem(list, func(o runtime.Object) error {
				images = append(images, specImages(podSpecOf(o))...)
				return nil
			})
		}
		if err != nil {
			return nil, fmt.Errorf("cannot list the %s of all namespaces: %w", workload.kind, err)
		}
	}
	return images, nil
}

func podSpecOf(o runtime.Object) corev1.PodSpec {
	switch w := o.(type) {
	case *appsv1.Deployment:
		return w.Spec.Template.Spec
	case *appsv1.ReplicaSet:
		return w.Spec.Template.Spec
	case *appsv1.StatefulSet:
		return w.Spec.Template.Spec
	case *appsv1.DaemonSet:
		return w.Spec.Template.Spec
	case *batchv1.Job:
		return w.Spec.Template.Spec
	case *batchv1.CronJob:
		return w.Spec.JobTemplate.Spec.Template.Spec
	}
	return corev1.PodSpec{}
}

func specImages(spec corev1.PodSpec) []string {
	var images []string
	for _, c := range slices.Concat(spec.InitContainers, spec.Containers) {
		images = append(images, c.Image)
	}
	for _, c := range spec.EphemeralContainers {
		images = append(images, c.Image)
	}
	return images
}
