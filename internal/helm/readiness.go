package helm

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pterm/pterm"
	release "helm.sh/helm/v4/pkg/release/v1"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
)

const readinessPollInterval = 5 * time.Second

// workload is an object of a release that starts pods. Workloads come from the
// manifest, because the label app.kubernetes.io/instance is only a convention
// and many charts do not set it.
type workload struct {
	kind, namespace, name string
	pods                  metav1.ListOptions // selects the pods of the workload
	scaledToZero          bool
}

// releaseWorkloads lists the workloads in the manifest of a release.
func releaseWorkloads(manifest, namespace string) ([]workload, error) {
	objects, err := parseManifest(manifest, namespace, func(schema.GroupVersionKind) bool { return false })
	if err != nil {
		return nil, fmt.Errorf("failed to read the manifest of the release: %w", err)
	}
	var found []workload
	for key, object := range objects {
		w := workload{kind: key.kind, namespace: key.namespace, name: key.name}
		switch key.group + "/" + key.kind {
		case "/Pod":
			w.pods.FieldSelector = "metadata.name=" + key.name
		case "batch/Job":
			w.pods.LabelSelector = "job-name=" + key.name
		case "apps/Deployment", "apps/StatefulSet", "apps/DaemonSet", "apps/ReplicaSet":
			spec, _ := object["spec"].(map[string]any)
			selector, _ := spec["selector"].(map[string]any)
			var labels metav1.LabelSelector
			if err := runtime.DefaultUnstructuredConverter.FromUnstructured(selector, &labels); err != nil {
				return nil, fmt.Errorf("failed to read the selector of %s/%s: %w", key.kind, key.name, err)
			}
			w.pods.LabelSelector = metav1.FormatLabelSelector(&labels)
			replicas, set := spec["replicas"]
			w.scaledToZero = set && fmt.Sprint(replicas) == "0"
		default:
			continue
		}
		found = append(found, w)
	}
	return found, nil
}

// listReleasePods returns the pods of the workloads, and those that carry the
// label of the release, such as pods an operator started.
func listReleasePods(ctx context.Context, client kubernetes.Interface, workloads []workload, namespace, releaseName string) ([]corev1.Pod, error) {
	seen := map[string]bool{}
	var pods []corev1.Pod
	list := func(namespace string, options metav1.ListOptions) error {
		found, err := client.CoreV1().Pods(namespace).List(ctx, options)
		if err != nil {
			return err
		}
		for _, pod := range found.Items {
			if id := pod.Namespace + "/" + pod.Name; !seen[id] {
				seen[id] = true
				pods = append(pods, pod)
			}
		}
		return nil
	}
	if err := list(namespace, metav1.ListOptions{LabelSelector: fmt.Sprintf(appKubernets, releaseName)}); err != nil {
		return nil, err
	}
	for _, w := range workloads {
		if err := list(w.namespace, w.pods); err != nil {
			return nil, err
		}
	}
	return pods, nil
}

// getPods returns the pods of the latest revision of a release.
func getPods(namespace, releaseName string) ([]corev1.Pod, error) {
	client, err := getKubeClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return listReleasePods(ctx, client, latestWorkloads(namespace, releaseName), namespace, releaseName)
}

// latestWorkloads returns nothing for a release that cannot be read, which
// leaves the pods with the label of the release.
func latestWorkloads(namespace, releaseName string) []workload {
	cfg, err := initActionConfig(namespace, false)
	if err != nil {
		return nil
	}
	last, err := cfg.Releases.Last(releaseName)
	if err != nil {
		return nil
	}
	rel, err := v1Release(last)
	if err != nil {
		return nil
	}
	workloads, err := releaseWorkloads(rel.Manifest, namespace)
	if err != nil {
		return nil
	}
	return workloads
}

// verifyFinalReadiness waits until every workload of the release runs its new
// version and every pod is ready. With failFast, a pod that cannot start ends
// the wait at once.
func verifyFinalReadiness(rel *release.Release, timeout time.Duration, failFast, debug bool) error {
	client, err := getKubeClient()
	if err != nil {
		return fmt.Errorf(kubErrorMgs, err)
	}
	workloads, err := releaseWorkloads(rel.Manifest, rel.Namespace)
	if err != nil {
		return err
	}

	deadline := time.Now().Add(timeout)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		waiting, pods, err := checkRelease(ctx, client, workloads, rel, failFast)
		cancel()
		if err != nil {
			return err
		}
		if waiting == "" {
			return nil
		}
		if debug {
			pterm.Printf("Not ready yet: %s\n", waiting)
		}
		if time.Now().Add(readinessPollInterval).After(deadline) {
			// Naming each pod and its reason puts the cause in the error, the job
			// summary and the AI prompt, so nobody has to go and look.
			return withPodReasons(fmt.Errorf("readiness verification timed out after %s: %s", timeout, waiting), client, pods)
		}
		time.Sleep(readinessPollInterval)
	}
}

// checkRelease says what the release still waits for, or nothing when it is
// ready. Its error is final: waiting longer cannot help.
func checkRelease(ctx context.Context, client kubernetes.Interface, workloads []workload, rel *release.Release, failFast bool) (string, []corev1.Pod, error) {
	pods, err := listReleasePods(ctx, client, workloads, rel.Namespace, rel.Name)
	if err != nil {
		return "the pods could not be listed: " + err.Error(), nil, nil
	}
	// Old pods that are shutting down say nothing about the new version.
	pods = slices.DeleteFunc(pods, func(pod corev1.Pod) bool { return pod.DeletionTimestamp != nil })
	if i := slices.IndexFunc(pods, func(pod corev1.Pod) bool { return isPodInFailureState(&pod) }); failFast && i >= 0 {
		return "", pods, fmt.Errorf("pod %s failed: %s", pods[i].Name, getPodFailureReason(ctx, client, &pods[i]))
	}

	var waiting []string
	needsPods := false
	for _, w := range workloads {
		needsPods = needsPods || !w.scaledToZero
		status, err := w.waitingFor(ctx, client)
		if err != nil {
			return "", pods, err
		}
		if status != "" {
			waiting = append(waiting, fmt.Sprintf("%s/%s: %s", w.kind, w.name, status))
		}
	}
	if len(waiting) > 0 {
		return strings.Join(waiting, ", "), pods, nil
	}
	if needsPods && len(pods) == 0 {
		return "no pods were found for this release", pods, nil
	}
	if slices.ContainsFunc(pods, podNotReady) {
		return "not every pod is ready", pods, nil
	}
	return "", pods, nil
}

func podNotReady(pod corev1.Pod) bool { return !isPodReady(pod) }

// withPodReasons adds to an error why pods are not ready. Helm itself often says
// no more than "context deadline exceeded".
func withPodReasons(err error, client *kubernetes.Clientset, pods []corev1.Pod) error {
	if !slices.ContainsFunc(pods, podNotReady) {
		return err
	}
	return fmt.Errorf("%w: %s", err, describeUnreadyPods(client, pods))
}

// waitingFor says why a workload is not ready. A cluster that cannot answer is
// a reason to wait, like any other.
func (w workload) waitingFor(ctx context.Context, client kubernetes.Interface) (string, error) {
	switch w.kind {
	case "Deployment":
		dep, err := client.AppsV1().Deployments(w.namespace).Get(ctx, w.name, metav1.GetOptions{})
		if err != nil {
			return err.Error(), nil
		}
		return deploymentWaitingFor(dep), nil
	case "StatefulSet":
		set, err := client.AppsV1().StatefulSets(w.namespace).Get(ctx, w.name, metav1.GetOptions{})
		if err != nil {
			return err.Error(), nil
		}
		return countReady(set.Generation, set.Status.ObservedGeneration, set.Status.ReadyReplicas, replicasOf(set.Spec.Replicas)), nil
	case "DaemonSet":
		set, err := client.AppsV1().DaemonSets(w.namespace).Get(ctx, w.name, metav1.GetOptions{})
		if err != nil {
			return err.Error(), nil
		}
		return countReady(set.Generation, set.Status.ObservedGeneration, set.Status.NumberReady, set.Status.DesiredNumberScheduled), nil
	case "Job":
		job, err := client.BatchV1().Jobs(w.namespace).Get(ctx, w.name, metav1.GetOptions{})
		if err != nil {
			return "", nil // a finished job may remove itself
		}
		for _, c := range job.Status.Conditions {
			if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue {
				return "", fmt.Errorf("job %s failed: %s", w.name, c.Message)
			}
		}
	}
	return "", nil
}

// deploymentWaitingFor looks at the new pods first: the old ones stay ready
// while a quota or an admission rule keeps the new ones from starting.
func deploymentWaitingFor(dep *appsv1.Deployment) string {
	want := replicasOf(dep.Spec.Replicas)
	if dep.Status.ObservedGeneration >= dep.Generation && dep.Status.UpdatedReplicas < want {
		status := fmt.Sprintf("%d/%d updated", dep.Status.UpdatedReplicas, want)
		for _, c := range dep.Status.Conditions {
			if c.Type == appsv1.DeploymentReplicaFailure && c.Status == corev1.ConditionTrue {
				status += ", " + c.Message
			}
		}
		return status
	}
	return countReady(dep.Generation, dep.Status.ObservedGeneration, dep.Status.ReadyReplicas, want)
}

func countReady(generation, observed int64, ready, want int32) string {
	if observed < generation {
		return "the change has not been picked up yet"
	}
	if ready < want {
		return fmt.Sprintf("%d/%d ready", ready, want)
	}
	return ""
}

func replicasOf(replicas *int32) int32 {
	if replicas == nil {
		return 1
	}
	return *replicas
}
