package helm

import (
	"context"
	"io"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
)

const defaultPodLogTailLines int64 = 100

type cachedPodDiagnostics struct {
	current    map[string]string // container -> current logs
	previous   map[string]string // container -> previous logs
	events     []corev1.Event
	capturedAt time.Time
	podExists  bool
}

func newCachedPodDiagnostics() *cachedPodDiagnostics {
	return &cachedPodDiagnostics{
		current:  make(map[string]string),
		previous: make(map[string]string),
	}
}

type podLogFetchOpts struct {
	container string
	previous  bool
	tailLines int64
}

// fetchPodContainerLogs retrieves logs for a pod container (kubectl logs equivalent).
func fetchPodContainerLogs(
	clientset kubernetes.Interface,
	namespace, podName string,
	opts podLogFetchOpts,
) (string, error) {
	tail := opts.tailLines
	if tail <= 0 {
		tail = defaultPodLogTailLines
	}

	podLogOpts := corev1.PodLogOptions{
		Container: opts.container,
		TailLines: &tail,
		Previous:  opts.previous,
	}

	req := clientset.CoreV1().Pods(namespace).GetLogs(podName, &podLogOpts)
	stream, err := req.Stream(context.Background())
	if err != nil {
		return "", err
	}
	defer stream.Close()

	buf := new(strings.Builder)
	if _, err := io.Copy(buf, stream); err != nil {
		return "", err
	}

	return buf.String(), nil
}

func isContainerStatusUnhealthy(cs corev1.ContainerStatus) bool {
	if cs.State.Waiting != nil {
		switch cs.State.Waiting.Reason {
		case "CrashLoopBackOff", "ImagePullBackOff", "ErrImagePull",
			"CreateContainerConfigError", "InvalidImageName", "CreateContainerError",
			"RunContainerError", "StartError":
			return true
		}
	}
	if cs.State.Terminated != nil && cs.State.Terminated.ExitCode != 0 {
		return true
	}
	if cs.LastTerminationState.Terminated != nil && cs.LastTerminationState.Terminated.ExitCode != 0 {
		return true
	}
	return false
}

func containerNeedsPreviousLogs(cs corev1.ContainerStatus) bool {
	if cs.LastTerminationState.Terminated != nil {
		return true
	}
	if cs.State.Waiting != nil && cs.State.Waiting.Reason == "CrashLoopBackOff" {
		return true
	}
	if cs.RestartCount > 0 {
		return true
	}
	return false
}

type containerLogTarget struct {
	name     string
	init     bool
	previous bool
}

func containersForLogFetch(pod *corev1.Pod) []containerLogTarget {
	seen := make(map[string]bool)
	var targets []containerLogTarget

	add := func(name string, init bool, cs corev1.ContainerStatus) {
		key := name
		if init {
			key = "init:" + name
		}
		if seen[key] {
			return
		}
		seen[key] = true
		targets = append(targets, containerLogTarget{
			name:     name,
			init:     init,
			previous: containerNeedsPreviousLogs(cs),
		})
	}

	for _, cs := range pod.Status.InitContainerStatuses {
		if isContainerStatusUnhealthy(cs) || pod.Status.Phase == corev1.PodFailed {
			add(cs.Name, true, cs)
		}
	}

	statuses := pod.Status.ContainerStatuses
	if slices.ContainsFunc(statuses, isContainerStatusUnhealthy) {
		for _, cs := range statuses {
			if isContainerStatusUnhealthy(cs) {
				add(cs.Name, false, cs)
			}
		}
		return targets
	}
	for _, c := range pod.Spec.Containers {
		add(c.Name, false, findContainerStatus(*pod, c.Name))
	}
	return targets
}

func containerNeverStarted(cs corev1.ContainerStatus) bool {
	if cs.State.Waiting == nil {
		return false
	}
	switch cs.State.Waiting.Reason {
	case "ImagePullBackOff", "ErrImagePull", "InvalidImageName",
		"CreateContainerConfigError", "CreateContainerError", "PodInitializing":
		return true
	}
	return false
}

func capturePodDiagnostics(clientset kubernetes.Interface, namespace string, pod *corev1.Pod) *cachedPodDiagnostics {
	cache := newCachedPodDiagnostics()
	cache.capturedAt = time.Now()
	cache.podExists = true

	for _, target := range containersForLogFetch(pod) {
		if logs, err := fetchPodContainerLogs(clientset, namespace, pod.Name, podLogFetchOpts{
			container: target.name,
			previous:  false,
			tailLines: defaultPodLogTailLines,
		}); err == nil && strings.TrimSpace(logs) != "" {
			cache.current[target.name] = logs
		}

		if target.previous {
			if logs, err := fetchPodContainerLogs(clientset, namespace, pod.Name, podLogFetchOpts{
				container: target.name,
				previous:  true,
				tailLines: defaultPodLogTailLines,
			}); err == nil && strings.TrimSpace(logs) != "" {
				cache.previous[target.name] = logs
			}
		}
	}

	if events, err := getPodEvents(clientset, namespace, pod.Name); err == nil {
		cache.events = events
	}

	return cache
}

func mergePodDiagnostics(existing, fresh *cachedPodDiagnostics) *cachedPodDiagnostics {
	if existing == nil {
		return fresh
	}
	if fresh == nil {
		return existing
	}

	for k, v := range fresh.current {
		if v != "" {
			existing.current[k] = v
		}
	}
	for k, v := range fresh.previous {
		if v != "" {
			existing.previous[k] = v
		}
	}
	if len(fresh.events) > 0 {
		existing.events = fresh.events
	}
	if !fresh.capturedAt.IsZero() {
		existing.capturedAt = fresh.capturedAt
	}
	existing.podExists = fresh.podExists
	return existing
}

func (c *cachedPodDiagnostics) podRemoved() bool { return c != nil && !c.podExists }

// cachedOrLiveLogs returns nothing for a pod that is gone and has no saved logs.
func cachedOrLiveLogs(clientset kubernetes.Interface, namespace, podName, container string, previous bool, cache *cachedPodDiagnostics) (string, error) {
	if cache != nil {
		saved := cache.current
		if previous {
			saved = cache.previous
		}
		if logs := saved[container]; strings.TrimSpace(logs) != "" {
			return logs, nil
		}
	}
	if cache.podRemoved() {
		return "", nil
	}
	return fetchPodContainerLogs(clientset, namespace, podName, podLogFetchOpts{
		container: container,
		previous:  previous,
		tailLines: defaultPodLogTailLines,
	})
}

func findContainerStatus(pod corev1.Pod, name string) corev1.ContainerStatus {
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name == name {
			return cs
		}
	}
	return corev1.ContainerStatus{Name: name}
}
