package helm

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	release "helm.sh/helm/v4/pkg/release/v1"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes"
)

const readinessPollInterval = time.Second

// workload is an object of a release that starts pods. Workloads come from the
// manifest, because the label app.kubernetes.io/instance is only a convention
// and many charts do not set it.
type workload struct {
	kind, namespace, name string
	pods                  metav1.ListOptions // selects the pods of the workload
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

// settleTime is how long a release has to stay ready. A container without a
// readiness probe counts as ready until it crashes, even if that is at once.
var settleTime = 5 * time.Second

// verifyFinalReadiness waits until every workload of the release runs its new
// version and every pod is ready and stays so. A pod that cannot start ends the
// wait at once, unless it is one of the old pods from before an upgrade.
func verifyFinalReadiness(rel *release.Release, timeout time.Duration, old []corev1.Pod, debug bool) error {
	client, err := getKubeClient()
	if err != nil {
		return fmt.Errorf(kubErrorMgs, err)
	}
	workloads, err := releaseWorkloads(rel.Manifest, rel.Namespace)
	if err != nil {
		return err
	}

	deadline := time.Now().Add(timeout)
	var ready readyPeriod
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		waiting, pods, err := checkRelease(ctx, client, workloads, rel, old)
		cancel()
		if err != nil {
			return err
		}
		pause, end := readinessPollInterval, deadline
		if waiting != "" {
			ready = readyPeriod{}
		} else if ready.longEnough(pods) {
			return nil
		} else {
			// Pods that became ready in time also get the time to prove it.
			waiting, pause, end = "the pods have only just become ready", time.Second, deadline.Add(settleTime+2*time.Second)
		}
		debugf(debug, "Not ready yet: %s\n", waiting)
		if time.Now().Add(pause).After(end) {
			// Naming each pod and its reason puts the cause in the error, the job
			// summary and the AI prompt, so nobody has to go and look.
			return withPodReasons(fmt.Errorf("readiness verification timed out after %s: %s", timeout, waiting), client, pods)
		}
		time.Sleep(pause)
	}
}

// readyPeriod is the time in which all pods were ready and none restarted.
type readyPeriod struct {
	since    time.Time
	restarts map[string]int
}

func (r *readyPeriod) longEnough(pods []corev1.Pod) bool {
	if now := restartsByPod(pods); r.since.IsZero() || !maps.Equal(now, r.restarts) {
		r.since, r.restarts = time.Now(), now
	}
	return time.Since(r.since) >= settleTime || !slices.ContainsFunc(pods, startedLately)
}

// startedLately reports whether a pod still has to prove that it stays up. The
// others ran before the deploy, which did not change them. A minute allows for
// a clock that differs from that of the cluster.
func startedLately(pod corev1.Pod) bool {
	if pod.Status.Phase == corev1.PodSucceeded {
		return false
	}
	lately := func(at metav1.Time) bool { return at.IsZero() || time.Since(at.Time) < time.Minute }
	started := false
	for _, c := range pod.Status.ContainerStatuses {
		if c.State.Running == nil || lately(c.State.Running.StartedAt) {
			return true
		}
		started = true
	}
	return !started || slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && lately(c.LastTransitionTime)
	})
}

func restartsByPod(pods []corev1.Pod) map[string]int {
	restarts := map[string]int{}
	for _, pod := range pods {
		restarts[pod.Name] = getTotalRestarts(pod)
	}
	return restarts
}

// checkRelease says what the release still waits for, or nothing when it is
// ready. Its error is final: waiting longer cannot help.
func checkRelease(ctx context.Context, client kubernetes.Interface, workloads []workload, rel *release.Release, old []corev1.Pod) (string, []corev1.Pod, error) {
	pods, err := listReleasePods(ctx, client, workloads, rel.Namespace, rel.Name)
	if err != nil {
		return "the pods could not be listed: " + err.Error(), nil, nil
	}
	pods = currentPods(pods)
	if i := slices.IndexFunc(pods, func(pod corev1.Pod) bool { return cannotStart(pod) && !containsPod(old, pod) }); i >= 0 {
		return "", pods, fmt.Errorf("a pod cannot start: %s", describeUnreadyPods(client, pods[i:i+1]))
	}

	var waiting []string
	for _, w := range workloads {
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
	if slices.ContainsFunc(pods, podNotReady) {
		return "not every pod is ready", pods, nil
	}
	return "", pods, nil
}

// currentPods leaves out pods that are shutting down, which say nothing about
// the new version. Neither do failed ones with an owner: a Deployment replaces
// an evicted pod and a Job tries again, and their own status tells whether that
// worked.
func currentPods(pods []corev1.Pod) []corev1.Pod {
	return slices.DeleteFunc(pods, func(pod corev1.Pod) bool {
		return pod.DeletionTimestamp != nil || pod.Status.Phase == corev1.PodFailed && metav1.GetControllerOf(&pod) != nil
	})
}

// notReady lists the workloads and pods of a release that are not ready.
func notReady(ctx context.Context, client kubernetes.Interface, rel *release.Release) ([]string, error) {
	workloads, err := releaseWorkloads(rel.Manifest, rel.Namespace)
	if err != nil {
		return nil, err
	}
	pods, err := listReleasePods(ctx, client, workloads, rel.Namespace, rel.Name)
	if err != nil {
		return nil, fmt.Errorf("failed to list the pods of the release: %w", err)
	}
	found := []string{}
	for _, w := range workloads {
		status, err := w.waitingFor(ctx, client)
		if err != nil {
			status = err.Error()
		}
		if status != "" {
			found = append(found, fmt.Sprintf("%s/%s (%s)", w.kind, w.name, status))
		}
	}
	for _, pod := range currentPods(pods) {
		if podNotReady(pod) {
			found = append(found, fmt.Sprintf("Pod/%s (%s)", pod.Name, getKubectlLikeStatus(pod)))
		}
	}
	slices.Sort(found)
	return found, nil
}

// cannotStart reports a state that waiting does not improve. A few crashes do
// not count, as many applications restart until their database is up.
func cannotStart(pod corev1.Pod) bool {
	return pod.Status.Phase == corev1.PodFailed || isUnrecoverablePodStatus(getKubectlLikeStatus(pod)) ||
		!isPodReady(pod) && getTotalRestarts(pod) >= 3
}

func containsPod(pods []corev1.Pod, pod corev1.Pod) bool {
	return slices.ContainsFunc(pods, func(p corev1.Pod) bool { return p.UID == pod.UID })
}

func podNotReady(pod corev1.Pod) bool { return !isPodReady(pod) }

// withPodReasons adds to an error why pods are not ready. Helm itself often says
// no more than "context deadline exceeded".
func withPodReasons(err error, client kubernetes.Interface, pods []corev1.Pod) error {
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
		return statefulSetWaitingFor(set), nil
	case "DaemonSet":
		set, err := client.AppsV1().DaemonSets(w.namespace).Get(ctx, w.name, metav1.GetOptions{})
		if err != nil {
			return err.Error(), nil
		}
		return daemonSetWaitingFor(set), nil
	case "ReplicaSet":
		set, err := client.AppsV1().ReplicaSets(w.namespace).Get(ctx, w.name, metav1.GetOptions{})
		if err != nil {
			return err.Error(), nil
		}
		return rolloutWaitingFor(set.Generation, set.Status.ObservedGeneration, 0, 0, set.Status.ReadyReplicas, replicasOf(set.Spec.Replicas)), nil
	case "Job":
		job, err := client.BatchV1().Jobs(w.namespace).Get(ctx, w.name, metav1.GetOptions{})
		if err != nil {
			return "", nil // a finished job may remove itself
		}
		return jobWaitingFor(job)
	}
	return "", nil
}

func statefulSetWaitingFor(set *appsv1.StatefulSet) string {
	want, updated := replicasOf(set.Spec.Replicas), int32(0)
	if set.Spec.UpdateStrategy.Type != appsv1.OnDeleteStatefulSetStrategyType {
		updated = want
		if rolling := set.Spec.UpdateStrategy.RollingUpdate; rolling != nil && rolling.Partition != nil {
			updated -= *rolling.Partition
		}
	}
	return rolloutWaitingFor(set.Generation, set.Status.ObservedGeneration, set.Status.UpdatedReplicas, updated, set.Status.ReadyReplicas, want)
}

func daemonSetWaitingFor(set *appsv1.DaemonSet) string {
	want, updated := set.Status.DesiredNumberScheduled, int32(0)
	if set.Spec.UpdateStrategy.Type != appsv1.OnDeleteDaemonSetStrategyType {
		updated = want
	}
	return rolloutWaitingFor(set.Generation, set.Status.ObservedGeneration, set.Status.UpdatedNumberScheduled, updated, set.Status.NumberReady, want)
}

func jobWaitingFor(job *batchv1.Job) (string, error) {
	for _, c := range job.Status.Conditions {
		if c.Status != corev1.ConditionTrue {
			continue
		}
		switch c.Type {
		case batchv1.JobFailed:
			return "", fmt.Errorf("job %s failed: %s", job.Name, c.Message)
		case batchv1.JobComplete, batchv1.JobSuspended:
			return "", nil
		}
	}
	if job.Status.Failed > 0 {
		return "trying again after a failed pod", nil
	}
	if job.Status.Active == 0 && job.Status.Succeeded == 0 {
		return "no pod has started yet", nil
	}
	return "", nil
}

func deploymentWaitingFor(dep *appsv1.Deployment) string {
	if dep.Spec.Paused {
		return ""
	}
	want := replicasOf(dep.Spec.Replicas)
	status := rolloutWaitingFor(dep.Generation, dep.Status.ObservedGeneration, dep.Status.UpdatedReplicas, want, dep.Status.ReadyReplicas, want)
	for _, c := range dep.Status.Conditions {
		if status != "" && c.Type == appsv1.DeploymentReplicaFailure && c.Status == corev1.ConditionTrue {
			status += ", " + c.Message
		}
	}
	return status
}

// rolloutWaitingFor looks at the new pods first: the old ones stay ready while
// the new ones start, or while a quota or an admission rule keeps them out.
func rolloutWaitingFor(generation, observed int64, updated, wantUpdated, ready, want int32) string {
	switch {
	case observed < generation:
		return "the change has not been picked up yet"
	case updated < wantUpdated:
		return fmt.Sprintf("%d/%d updated", updated, wantUpdated)
	case ready < want:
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
