package helm

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	release "helm.sh/helm/v4/pkg/release/v1"
	"helm.sh/helm/v4/pkg/strvals"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

var appKubernets string = "app.kubernetes.io/instance=%s"
var kubErrorMgs string = "failed to get kube client: %w"
var none string = "<none>"

// HelmUpgrade performs a Helm upgrade operation with repo + local support
func HelmUpgrade(
	releaseName, chartRef, namespace string,
	setValues []string, valuesFiles []string, setLiteral []string,
	createNamespace, atomic bool,
	timeout time.Duration, debug bool,
	repoURL string, version string,
	wait bool,
	historyMax int,
	useAI bool, force bool,
	skipVerify bool,
) (err error) {
	startTime := time.Now() // Track start time

	// Reported here rather than at each failure site. An upgrade can fail long
	// before any workload exists, at an unreachable cluster, a chart that will
	// not load, or values that will not parse, and those returns are exactly
	// the ones a reader of a failed Actions run needs explained. Hooking the
	// named return covers every path, including ones added later, instead of
	// relying on whoever adds the next early return to remember.
	defer func() {
		if err != nil {
			ReportFailureToCI(namespace, releaseName, "Helm upgrade", err)
		}
	}()

	debugf(debug, "Upgrading %s in namespace %s with chart %s (repo: %s, version: %s)\n", releaseName, namespace, chartRef, repoURL, version)
	debugf(debug, "Atomic: %t, wait: %t, force: %t, timeout: %v, history max: %d\n", atomic, wait, force, timeout, historyMax)

	fail := func(what string, err error) error {
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("%s: %w", what, err)
	}

	if createNamespace {
		fmt.Printf("📦 Ensuring namespace '%s' exists...\n", namespace)
		if err := ensureNamespace(namespace); err != nil {
			return fail("namespace creation failed", err)
		}
	}

	actionConfig, err := initActionConfig(namespace, debug)
	if err != nil {
		return fail("failed to initialize helm", err)
	}
	if err := requireRelease(actionConfig, releaseName, namespace, debug); err != nil {
		return fail("release verification failed", err)
	}

	fmt.Printf("📊 Loading chart '%s'...\n", chartRef)
	chart, err := loadChart(chartRef, repoURL, version, debug)
	if err != nil {
		return fail("failed to load chart", err)
	}
	vals, err := loadAndMergeValuesWithSets(valuesFiles, setValues, setLiteral, debug)
	if err != nil {
		return fail("failed to load values", err)
	}

	client := action.NewUpgrade(actionConfig)
	client.Namespace = namespace
	client.RollbackOnFailure = atomic
	client.Timeout = timeout
	client.WaitStrategy = waitStrategy(wait || atomic)
	client.WaitForJobs = wait
	client.MaxHistory = historyMax
	client.ForceReplace = force
	client.ServerSideApply = serverSideApply(force)

	client.CleanupOnFail = true // This is key for atomic!
	client.SubNotes = true      // Better output
	client.DisableHooks = false // Ensure hooks run
	client.ResetValues = false
	client.ReuseValues = false
	client.PostRenderer = patchedBy(Kustomize)
	client.PostRenderStrategy = action.PostRenderStrategyNoHooks

	// Start upgrade
	fmt.Printf("🚀 Starting upgrade for release '%s'...\n", releaseName)
	upgradeStartTime := time.Now()

	podMonitor, stopMonitor := watchUpgrade(namespace, releaseName, debug)
	defer stopMonitor()

	oldPods, _ := getPods(namespace, releaseName) // only used to judge failures less strictly

	// Run the upgrade
	upgraded, err := upgradeWithCRDs(actionConfig, client, releaseName, chart, vals)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "\n%s\n", pterm.Red("The upgrade of "+releaseName+" failed."))
		printUnreadyPods(os.Stderr, namespace, releaseName, podMonitor)
		ReportFailureToCI(namespace, releaseName, "Helm upgrade", err)
		return fail("upgrade failed", err)
	}

	rel, err := v1Release(upgraded)
	if err != nil {
		return err
	}

	// Helm accepting the release says nothing about its pods, so success is only
	// announced once they have been checked.
	fmt.Printf("\n📨 Release sent to the cluster (took %s)\n", time.Since(upgradeStartTime).Round(time.Second))

	// Readiness is verified on every upgrade, not only when --wait is passed.
	// It asks for success instead of a list of known failures, because
	// Kubernetes has hundreds of ways to leave a pod unready.
	if !skipVerify {
		fmt.Println("🔍 Checking its pods...")
		if err := verifyFinalReadiness(rel, timeout, oldPods, debug); err != nil {
			fmt.Printf("\n%s\n", pterm.Red("The new version of "+releaseName+" is not healthy."))
			printUnreadyPods(os.Stderr, namespace, releaseName, podMonitor)
			return fail("upgrade failed", undoIf(atomic, actionConfig, rel, timeout, err))
		}
	}
	announceUpgrade(rel, time.Since(startTime).Round(time.Second), skipVerify)
	return nil
}

func requireRelease(actionConfig *action.Configuration, releaseName, namespace string, debug bool) error {
	exists, err := releaseExists(actionConfig, releaseName, namespace, debug)
	if err == nil && !exists {
		err = fmt.Errorf("release %s not found in namespace %s", releaseName, namespace)
	}
	return err
}

// watchUpgrade records what goes wrong with the pods during an upgrade. Without
// a cluster to watch the monitor is nil, and the upgrade itself reports that.
func watchUpgrade(namespace, releaseName string, debug bool) (*upgradePodMonitor, func()) {
	monitor, err := newUpgradePodMonitor(namespace, releaseName, debug)
	if err != nil {
		debugf(debug, "Could not start upgrade pod monitor: %v\n", err)
		return nil, func() { /* there is nothing to stop */ }
	}
	monitor.start()
	return monitor, monitor.stop
}

func announceUpgrade(rel *release.Release, took time.Duration, skipVerify bool) {
	if kube, err := getKubeClient(); err == nil {
		printRelease(kube, rel)
	}
	if skipVerify {
		fmt.Printf("\n⚠️  %s revision %d was applied in %s. Readiness was not checked (--skip-verify).\n", rel.Name, rel.Version, took)
	} else {
		fmt.Printf("\n✅ %s revision %d is healthy in namespace %s (took %s)\n", rel.Name, rel.Version, rel.Namespace, took)
	}
}

// loadChart resolves both local and repo-based charts
// loadChart resolves both local, repo-based, and OCI charts
func loadChart(chartRef, repoURL, version string, debug bool) (*chart.Chart, error) {
	debugf(debug, "Resolving chart: %s\n", chartRef)

	// Check for OCI registry reference FIRST
	if strings.HasPrefix(chartRef, "oci://") {
		fmt.Printf("🐳 Loading OCI chart from registry...\n")
		return LoadOCIChart(chartRef, version, newSettings(), debug)
	}

	// Local path (./chart or /path/to/chart)
	if strings.HasPrefix(chartRef, "./") || strings.HasPrefix(chartRef, "/") {
		absPath, err := filepath.Abs(chartRef)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve chart path: %w", err)
		}
		debugf(debug, "Loading local chart from: %s\n", absPath)
		return loadChartFiles(absPath)
	}

	// Repo chart (repo/chart)
	settings := newSettings()
	chartPathOptions := action.ChartPathOptions{
		RepoURL: repoURL,
		Version: version,
	}

	debugf(debug, "Fetching chart %s from repo (version=%s, repo=%s)\n", chartRef, version, repoURL)
	cp, err := chartPathOptions.LocateChart(chartRef, settings)
	if err != nil {
		return nil, fmt.Errorf("failed to locate chart %s: %w", chartRef, err)
	}

	debugf(debug, "Chart resolved to local path: %s\n", cp)

	return loadChartFiles(cp)
}

func initActionConfig(namespace string, debug bool) (*action.Configuration, error) {
	actionConfig, err := newActionConfig(newSettings(), namespace, debug)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize helm config: %w", err)
	}
	return actionConfig, nil
}

// settingError does not quote what Helm says about a bad setting, because that
// contains the setting. A comma in a password is enough to end up here.
func settingError(flag, setting string) error {
	name, _, ok := strings.Cut(setting, "=")
	if !ok {
		return fmt.Errorf("invalid %s: one part has no name. A comma starts a new setting, so put a value with a comma in a values file", flag)
	}
	return fmt.Errorf("invalid %s for %q. Expected name=value", flag, name)
}

func loadAndMergeValuesWithSets(valuesFiles, setValues, setLiteralValues []string, debug bool) (map[string]interface{}, error) {
	debugf(debug, "Values files: %v, --set: %s, --set-literal: %s\n", valuesFiles, settingNames(setValues), settingNames(setLiteralValues))

	vals := make(map[string]interface{})
	for _, f := range valuesFiles {
		path, err := filepath.Abs(f)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve path %s: %w", f, err)
		}
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("values file not found: %s", path)
		}
		current, err := readValues(path)
		if err != nil {
			return nil, fmt.Errorf("failed to read %s: %w", path, err)
		}
		vals = mergeMaps(vals, current)
	}
	for _, set := range setValues {
		if err := strvals.ParseInto(set, vals); err != nil {
			return nil, settingError("--set", set)
		}
	}
	for _, set := range setLiteralValues {
		if err := strvals.ParseIntoString(set, vals); err != nil {
			return nil, settingError("--set-literal", set)
		}
	}
	return vals, nil
}

func isPodReady(pod corev1.Pod) bool {
	// Pod is considered ready if:
	// 1. It's Running and has Ready condition true
	// 2. It's Succeeded (for Jobs and similar workloads)

	if pod.Status.Phase == corev1.PodSucceeded {
		return true
	}

	if pod.Status.Phase != corev1.PodRunning {
		return false
	}

	return hasReadyCondition(&pod)
}

func hasReadyCondition(pod *corev1.Pod) bool {
	return slices.ContainsFunc(pod.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
	})
}

// Helper function to get pod events
func getPodEvents(clientset kubernetes.Interface, namespace, podName string) ([]corev1.Event, error) {
	events, err := clientset.CoreV1().Events(namespace).List(context.Background(), metav1.ListOptions{
		FieldSelector: fmt.Sprintf("involvedObject.name=%s,involvedObject.kind=Pod", podName),
	})
	if err != nil {
		return nil, err
	}

	// Sort by most recent
	sort.Slice(events.Items, func(i, j int) bool {
		return events.Items[i].LastTimestamp.After(events.Items[j].LastTimestamp.Time)
	})

	// Return last 5 events
	limit := 5
	if len(events.Items) < limit {
		limit = len(events.Items)
	}

	return events.Items[:limit], nil
}

// Helper function to get total restart count
func getTotalRestarts(pod corev1.Pod) int {
	total := 0
	for _, cs := range pod.Status.ContainerStatuses {
		total += int(cs.RestartCount)
	}
	return total
}

// ---------

// printPodStatus shows the pods of a release. verifyFinalReadiness judges them.
func printPodStatus(namespace, releaseName string) {
	pods, err := getPods(namespace, releaseName)
	if err != nil {
		pterm.Warning.Printfln("Could not list the pods: %v", err)
		return
	}
	if len(pods) == 0 {
		fmt.Println("This release has no pods.")
		return
	}

	table := pterm.TableData{{"POD", "STATUS", "READY", "RESTARTS", "AGE"}}
	for _, pod := range pods {
		ready := 0
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.Ready {
				ready++
			}
		}
		table = append(table, []string{
			pod.Name,
			getKubectlLikeStatus(pod),
			fmt.Sprintf("%d/%d", ready, len(pod.Spec.Containers)),
			fmt.Sprint(getTotalRestarts(pod)),
			time.Since(pod.CreationTimestamp.Time).Round(time.Second).String(),
		})
	}
	_ = pterm.DefaultTable.WithHasHeader().WithData(table).Render()
}

// getKubectlLikeStatus says in a word or two what a pod is doing, much like the
// STATUS column of kubectl get pods.
func getKubectlLikeStatus(pod corev1.Pod) string {
	if pod.DeletionTimestamp != nil {
		return "Terminating"
	}
	containers := pod.Status.ContainerStatuses
	switch pod.Status.Phase {
	case corev1.PodPending:
		return pendingStatus(containers)
	case corev1.PodRunning:
		if i := slices.IndexFunc(containers, func(cs corev1.ContainerStatus) bool { return !cs.Ready }); i >= 0 {
			return runningStatus(containers[i])
		}
		if !hasReadyCondition(&pod) {
			return "Running(NotReady)"
		}
	case corev1.PodFailed:
		return failedStatus(containers)
	}
	return string(pod.Status.Phase)
}

func pendingStatus(containers []corev1.ContainerStatus) string {
	for _, cs := range containers {
		if cs.State.Waiting == nil {
			continue
		}
		switch reason := cs.State.Waiting.Reason; reason {
		case "ImagePullBackOff", "ErrImagePull", "CrashLoopBackOff":
			return reason
		default:
			return "Pending:" + reason
		}
	}
	return "Pending"
}

// runningStatus is about the first container that is not ready.
func runningStatus(cs corev1.ContainerStatus) string {
	switch {
	case cs.State.Waiting != nil && cs.State.Waiting.Reason != "":
		return "Running:" + cs.State.Waiting.Reason
	case cs.State.Terminated != nil && cs.State.Terminated.Reason != "":
		return "Running:" + cs.State.Terminated.Reason
	}
	return "Running"
}

func failedStatus(containers []corev1.ContainerStatus) string {
	for _, cs := range containers {
		if cs.State.Terminated == nil {
			continue
		}
		if cs.State.Terminated.Reason != "" {
			return "Failed:" + cs.State.Terminated.Reason
		}
		if cs.State.Terminated.ExitCode != 0 {
			return fmt.Sprintf("Failed:ExitCode%d", cs.State.Terminated.ExitCode)
		}
	}
	return "Failed"
}

// unrecoverablePodStatuses are pod states that waiting does not fix. A crash
// loop and a missing Secret are not among them: the database or the operator
// that writes the Secret may still be starting.
var unrecoverablePodStatuses = []string{
	"ImagePullBackOff",
	"ErrImagePull",
	"InvalidImageName",
	"CreateContainerError",
}

// isUnrecoverablePodStatus reports whether a rendered pod status describes a
// state that waiting will not fix.
//
// A pod pulling an image that does not exist stays in Pending forever. Waiting
// longer is not a remedy, and reporting it as a slow rollout hides a deploy
// that has already failed.
func isUnrecoverablePodStatus(status string) bool {
	for _, s := range unrecoverablePodStatuses {
		if strings.Contains(status, s) {
			return true
		}
	}
	return false
}

// describeUnreadyPods summarises why the pods of a release are not ready.
//
// The classifiers are used here rather than to decide the exit code. Deciding
// by pattern was open by default, so an unrecognised state passed; explaining
// by pattern is safe, because an unrecognised state simply falls back to
// whatever Kubernetes said.
func describeUnreadyPods(clientset kubernetes.Interface, pods []corev1.Pod) string {
	if len(pods) == 0 {
		return "no pods were found for this release"
	}

	var causes []string
	names := map[string][]string{}
	for _, pod := range pods {
		if isPodReady(pod) {
			continue
		}
		cause := podCause(clientset, &pod)
		if names[cause] == nil {
			causes = append(causes, cause)
		}
		names[cause] = append(names[cause], pod.Name)
	}
	if len(causes) == 0 {
		return "workloads did not report ready in time"
	}
	parts := make([]string, len(causes))
	for i, cause := range causes {
		parts[i] = fmt.Sprintf("%s (%s)", names[cause][0], cause)
		if more := len(names[cause]) - 1; more > 0 {
			parts[i] = fmt.Sprintf("%s and %d more (%s)", names[cause][0], more, cause)
		}
	}
	return strings.Join(parts, "; ")
}

// podCause prefers what we know about the message, then the message itself, so
// that an unknown failure still says something.
func podCause(client kubernetes.Interface, pod *corev1.Pod) string {
	reason := ""
	if client != nil {
		reason = getPodFailureReason(context.Background(), client, pod)
	}
	return cmp.Or(describeImagePullFailure(imageFromPullMessage(reason), reason), describePendingBlocker(reason), reason, getKubectlLikeStatus(*pod))
}
