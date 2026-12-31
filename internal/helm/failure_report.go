package helm

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/pterm/pterm"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// printUnreadyPods says of every pod that is not ready what is wrong with it.
// Before an error, out is stderr, because CI systems read stdout and stderr
// separately and mix up their order. The monitor may be nil. It remembers pods that a rollback has removed.
func printUnreadyPods(out io.Writer, namespace, releaseName string, monitor *upgradePodMonitor) {
	client, err := getKubeClient()
	if err != nil {
		return // reported already
	}
	failed := failedPods(namespace, releaseName, monitor)

	// Ten replicas with the same problem need one explanation.
	like := map[string][]string{}
	var kinds []string
	for _, name := range slices.Sorted(maps.Keys(failed)) {
		pod := failed[name].pod
		kind := name
		if owner := metav1.GetControllerOf(pod); owner != nil {
			kind = owner.Name + " " + getKubectlLikeStatus(*pod)
		}
		if like[kind] == nil {
			kinds = append(kinds, kind)
			printPodFailure(out, client, namespace, *pod, failed[name].cache)
		}
		like[kind] = append(like[kind], name)
	}
	for _, kind := range kinds {
		if names := like[kind]; len(names) > 1 {
			_, _ = fmt.Fprintf(out, "\n%d more pods are in the state of %s: %s\n", len(names)-1, names[0], strings.Join(names[1:], ", "))
		}
	}
	if len(kinds) > 0 {
		_, _ = fmt.Fprintln(out)
	}
}

// failedPods returns the pods that are not ready now, and those the monitor saw
// fail that are gone since.
func failedPods(namespace, releaseName string, monitor *upgradePodMonitor) map[string]failedPodSnapshot {
	failed := map[string]failedPodSnapshot{}
	if monitor != nil {
		for _, s := range monitor.failedSnapshots() {
			failed[s.pod.Name] = s
		}
	}
	pods, _ := getPods(namespace, releaseName) // the error that brought us here says why
	for _, pod := range pods {
		if isPodReady(pod) || pod.DeletionTimestamp != nil {
			delete(failed, pod.Name) // it has recovered
		} else {
			failed[pod.Name] = failedPodSnapshot{pod: &pod, cache: failed[pod.Name].cache}
		}
	}
	return failed
}

func printPodFailure(out io.Writer, client kubernetes.Interface, namespace string, pod corev1.Pod, cache *cachedPodDiagnostics) {
	_, _ = fmt.Fprintf(out, "\n%s %s\n", pterm.Red("✗ Pod "+pod.Name+":"), getKubectlLikeStatus(pod))
	if cache.podRemoved() {
		_, _ = fmt.Fprintln(out, "  It has been removed since. This was saved before.")
	}
	cause := podCause(client, &pod)
	_, _ = fmt.Fprintln(out, "  "+cause)
	for _, cs := range pod.Status.ContainerStatuses {
		if text := exitText(cs); text != "" && !strings.Contains(cause, text) {
			_, _ = fmt.Fprintf(out, "  Container %s %s\n", cs.Name, text)
		}
	}

	var events []corev1.Event
	if cache != nil {
		events = cache.events
	}
	if len(events) == 0 {
		events, _ = getPodEvents(client, namespace, pod.Name)
	}
	// Events that repeat the cause in other words are left out.
	if describeImagePullFailure(imageFromPullMessage(waitingMessage(pod)), waitingMessage(pod)) == "" {
		for _, e := range events {
			if e.Type == corev1.EventTypeWarning && !strings.Contains(cause, e.Message) {
				_, _ = fmt.Fprintf(out, "  %s: %s\n", e.Reason, e.Message)
			}
		}
	}
	printPodLogs(out, client, namespace, pod, cache)
	if !cache.podRemoved() {
		_, _ = fmt.Fprintln(out, pterm.Gray("  More: kubectl describe pod "+pod.Name+" -n "+namespace))
	}
}

func waitingMessage(pod corev1.Pod) string {
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.State.Waiting != nil {
			return cs.State.Waiting.Reason + ": " + cs.State.Waiting.Message
		}
	}
	return ""
}

// exitText says how a container ended, now or the last time.
func exitText(cs corev1.ContainerStatus) string {
	ended := cs.State.Terminated
	if ended == nil {
		ended = cs.LastTerminationState.Terminated
	}
	if ended == nil {
		return ""
	}
	text := fmt.Sprintf("ended with exit code %d", ended.ExitCode)
	if ended.Reason != "" && ended.Reason != "Error" && ended.Reason != "Completed" {
		text += " (" + ended.Reason + ")"
	}
	if cs.RestartCount > 0 {
		text += fmt.Sprintf(", restarts: %d", cs.RestartCount)
	}
	if ended.Message != "" {
		text += ": " + ended.Message
	}
	return text
}

// printPodLogs prints the logs of the containers that failed. After a crash,
// those from before the restart come first, as they hold the reason.
func printPodLogs(out io.Writer, client kubernetes.Interface, namespace string, pod corev1.Pod, cache *cachedPodDiagnostics) {
	for _, target := range containersForLogFetch(&pod) {
		if containerNeverStarted(findContainerStatus(pod, target.name)) {
			continue
		}
		before := ""
		if target.previous {
			before, _ = cachedOrLiveLogs(client, namespace, pod.Name, target.name, true, cache)
			printLogs(out, "Logs of "+target.name+" before its last restart", before)
		}
		logs, err := cachedOrLiveLogs(client, namespace, pod.Name, target.name, false, cache)
		switch {
		case logs != before:
			printLogs(out, "Logs of "+target.name, logs)
		case err != nil && before == "":
			_, _ = fmt.Fprintf(out, "  No logs of %s: %v\n", target.name, err)
		}
	}
}

func printLogs(out io.Writer, title, logs string) {
	logs = strings.TrimSpace(logs)
	// Kubernetes answers like this when the container is gone already.
	if logs == "" || strings.HasPrefix(logs, "unable to retrieve container logs for ") {
		return
	}
	_, _ = fmt.Fprintf(out, "  %s:\n", title)
	for line := range strings.Lines(logs) {
		_, _ = fmt.Fprintf(out, "    %s %s\n", pterm.Gray("│"), strings.TrimRight(line, "\r\n"))
	}
}
