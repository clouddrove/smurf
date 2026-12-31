package helm

import (
	"context"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// getPodFailureReason extracts the detailed reason for pod failure
func getPodFailureReason(ctx context.Context, clientset kubernetes.Interface, pod *corev1.Pod) string {
	// Check container statuses first
	for _, status := range pod.Status.ContainerStatuses {
		if status.State.Waiting != nil {
			return stringFormat(status.State.Waiting.Reason, status.State.Waiting.Message)
		}
		if status.State.Terminated != nil {
			return "the container " + status.Name + " " + exitText(status)
		}
	}

	// Try to get events for more context
	events, err := clientset.CoreV1().Events(pod.Namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("involvedObject.name=%s,involvedObject.kind=Pod", pod.Name),
	})
	if err == nil && len(events.Items) > 0 {
		// Get the most recent event
		latestEvent := events.Items[len(events.Items)-1]
		return stringFormat(latestEvent.Reason, latestEvent.Message)
	}

	return string(pod.Status.Phase)
}

func stringFormat(s1, s2 string) string {
	return fmt.Sprintf("%s: %s", s1, s2)
}

// isPodInFailureState reports whether a pod needs somebody to fix it.
func isPodInFailureState(pod *corev1.Pod) bool {
	return pod.Status.Phase == corev1.PodFailed ||
		slices.ContainsFunc(pod.Status.ContainerStatuses, containerFailed)
}

func containerFailed(cs corev1.ContainerStatus) bool {
	if waiting := cs.State.Waiting; waiting != nil {
		switch waiting.Reason {
		case "ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError",
			"InvalidImageName", "CrashLoopBackOff", "CreateContainerError":
			return true
		}
	}
	terminated := cs.State.Terminated
	return terminated != nil &&
		(terminated.ExitCode != 0 || terminated.Reason == "Error" || terminated.Reason == "ContainerCannotRun")
}
