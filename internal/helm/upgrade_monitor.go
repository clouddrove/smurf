package helm

import (
	"slices"
	"sync"
	"time"

	"github.com/pterm/pterm"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
)

const upgradePodPollInterval = 2 * time.Second

type failedPodSnapshot struct {
	pod   *corev1.Pod
	cache *cachedPodDiagnostics
}

// upgradePodMonitor watches pods during a Helm upgrade and snapshots unhealthy states
// plus logs/events before atomic rollback removes pods from the cluster.
type upgradePodMonitor struct {
	clientset   kubernetes.Interface
	namespace   string
	releaseName string
	debug       bool

	mu          sync.Mutex
	snapshots   map[string]*corev1.Pod
	diagnostics map[string]*cachedPodDiagnostics
	seenPods    map[string]bool
	stopCh      chan struct{}
	doneCh      chan struct{}
}

func newUpgradePodMonitor(namespace, releaseName string, debug bool) (*upgradePodMonitor, error) {
	clientset, err := getKubeClient()
	if err != nil {
		return nil, err
	}

	return &upgradePodMonitor{
		clientset:   clientset,
		namespace:   namespace,
		releaseName: releaseName,
		debug:       debug,
		snapshots:   make(map[string]*corev1.Pod),
		diagnostics: make(map[string]*cachedPodDiagnostics),
		seenPods:    make(map[string]bool),
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
	}, nil
}

func (m *upgradePodMonitor) start() {
	go func() {
		defer close(m.doneCh)

		ticker := time.NewTicker(upgradePodPollInterval)
		defer ticker.Stop()

		m.poll()
		for {
			select {
			case <-m.stopCh:
				m.poll()
				return
			case <-ticker.C:
				m.poll()
			}
		}
	}()
}

func (m *upgradePodMonitor) stop() {
	select {
	case <-m.stopCh:
	default:
		close(m.stopCh)
	}
	<-m.doneCh
}

func (m *upgradePodMonitor) poll() {
	pods, err := getPods(m.namespace, m.releaseName)
	if err != nil {
		if m.debug {
			pterm.Debug.Printf("upgrade monitor: failed to list pods: %v\n", err)
		}
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	currentPods := make(map[string]bool, len(pods))
	for i := range pods {
		pod := pods[i]
		currentPods[pod.Name] = true
		m.seenPods[pod.Name] = true

		if isPodUnhealthyForUpgrade(&pod) {
			m.snapshots[pod.Name] = pod.DeepCopy()
			fresh := capturePodDiagnostics(m.clientset, m.namespace, &pod)
			m.diagnostics[pod.Name] = mergePodDiagnostics(m.diagnostics[pod.Name], fresh)

			if m.debug {
				pterm.Debug.Printf("upgrade monitor: captured diagnostics for unhealthy pod %s\n", pod.Name)
			}
		}
	}

	// Pods that disappeared (scaled down / rollback) — mark cache as pod removed
	for name := range m.seenPods {
		if currentPods[name] {
			continue
		}
		if cache, ok := m.diagnostics[name]; ok {
			cache.podExists = false
		}
		if m.debug {
			pterm.Debug.Printf("upgrade monitor: pod %s removed from cluster\n", name)
		}
	}
}

func (m *upgradePodMonitor) failedSnapshots() []failedPodSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	result := make([]failedPodSnapshot, 0, len(m.snapshots))
	for name, pod := range m.snapshots {
		cache := m.diagnostics[name]
		if cache == nil {
			cache = newCachedPodDiagnostics()
			cache.podExists = false
		}
		result = append(result, failedPodSnapshot{
			pod:   pod.DeepCopy(),
			cache: cache,
		})
	}
	return result
}

func isPodUnhealthyForUpgrade(pod *corev1.Pod) bool {
	if isPodInFailureState(pod) {
		return true
	}
	return pod.Status.Phase == corev1.PodRunning && !isPodReady(*pod) &&
		slices.ContainsFunc(pod.Status.ContainerStatuses, func(cs corev1.ContainerStatus) bool {
			return !cs.Ready && cs.State.Waiting != nil
		})
}
