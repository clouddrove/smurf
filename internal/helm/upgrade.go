package helm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/chart/common"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/strvals"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

var timeFormat string = "15:04:05"
var dateTimeFormat string = "2006-01-02 15:04:05"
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

	if debug {
		pterm.Println("=== HELM UPGRADE STARTED ===")
		pterm.Printf("Start time: %s\n", startTime.Format(timeFormat))
		pterm.Printf("Release: %s\n", releaseName)
		pterm.Printf("Chart: %s\n", chartRef)
		pterm.Printf("Namespace: %s\n", namespace)
		pterm.Printf("Create Namespace: %t\n", createNamespace)
		pterm.Printf("Atomic: %t\n", atomic)
		pterm.Printf("Timeout: %v\n", timeout)
		pterm.Printf("Wait: %t\n", wait)
		pterm.Printf("Force: %t (Helm native flag)\n", force)
		pterm.Printf("Set values: %v\n", setValues)
		pterm.Printf("Values files: %v\n", valuesFiles)
		pterm.Printf("Set literal: %v\n", setLiteral)
		pterm.Printf("Repo URL: %s\n", repoURL)
		pterm.Printf("Version: %s\n", version)
		pterm.Printf("History Max: %d\n", historyMax)
	}

	// Handle namespace creation
	fmt.Printf("📦 Ensuring namespace '%s' exists...\n", namespace)
	if createNamespace {
		if debug {
			pterm.Println("Creating namespace if not exists...")
		}
		if err := ensureNamespace(namespace, debug); err != nil {
			printErrorSummary("namespace creation failed", releaseName, namespace, chartRef, err)
			ai.AIExplainError(useAI, err.Error())
			return fmt.Errorf("namespace creation failed: %w", err)
		}
	}

	// Initialize action config
	fmt.Printf("⚙️  Initializing Helm configuration...\n")
	actionConfig, err := initActionConfig(namespace, debug)
	if err != nil {
		printErrorSummary("failed to initialize helm", releaseName, namespace, chartRef, err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to initialize helm: %w", err)
	}

	// Verify release exists or not
	if err := verifyReleaseExists(actionConfig, releaseName, namespace, debug); err != nil {
		printErrorSummary("release verification failed", releaseName, namespace, chartRef, err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("release verification failed: %w", err)
	}

	// Load chart (supports repo + local)
	fmt.Printf("📊 Loading chart '%s'...\n", chartRef)
	chart, err := loadChart(chartRef, repoURL, version, debug)
	if err != nil {
		printErrorSummary("failed to load chart", releaseName, namespace, chartRef, err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to load chart: %w", err)
	}
	if debug {
		pterm.Printf("Chart loaded: %s (version %s)\n", chart.Name(), chart.Metadata.Version)
	}

	// Load and merge values
	fmt.Printf("📝 Processing values and configurations...\n")
	vals, err := loadAndMergeValuesWithSets(valuesFiles, setValues, setLiteral, debug)
	if err != nil {
		printErrorSummary("failed to load values", releaseName, namespace, chartRef, err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to load values: %w", err)
	}

	// Create upgrade client
	fmt.Printf("🛠️  Setting up upgrade action...\n")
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

	if debug {
		pterm.Printf("Upgrade client configured:\n")
		pterm.Printf("  - Namespace: %s\n", client.Namespace)
		pterm.Printf("  - Atomic: %t\n", client.RollbackOnFailure)
		pterm.Printf("  - Timeout: %v\n", client.Timeout)
		pterm.Printf("  - History Max: %d\n", client.MaxHistory)
		pterm.Printf("  - Force: %t\n", client.ForceReplace)
	}

	// Start upgrade
	fmt.Printf("🚀 Starting upgrade for release '%s'...\n", releaseName)
	upgradeStartTime := time.Now()

	podMonitor, monitorErr := newUpgradePodMonitor(namespace, releaseName, debug)
	if monitorErr != nil {
		if debug {
			pterm.Warning.Printf("Could not start upgrade pod monitor: %v\n", monitorErr)
		}
	} else {
		podMonitor.start()
		defer podMonitor.stop()
	}

	oldPods, _ := getPods(namespace, releaseName) // only used to judge failures less strictly

	// Run the upgrade
	upgraded, err := client.Run(releaseName, chart, vals)
	if err != nil {
		if podMonitor != nil {
			printUpgradeFailureDiagnostics(namespace, releaseName, podMonitor, atomic, err, debug)
		} else {
			describeFailedResources(namespace, releaseName)
			printReleaseResources(namespace, releaseName)
		}
		printErrorSummary("Helm upgradation", releaseName, namespace, chartRef, err)
		ReportFailureToCI(namespace, releaseName, "Helm upgrade", err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("upgrade failed: %w", err)
	}

	rel, err := v1Release(upgraded)
	if err != nil {
		return err
	}

	upgradeEndTime := time.Now()
	upgradeDuration := upgradeEndTime.Sub(upgradeStartTime).Round(time.Second)

	// Helm accepting the release says nothing about its pods, so success is only
	// announced once they have been checked.
	fmt.Printf("\n📨 Release sent to the cluster (took %s). Checking its pods...\n", upgradeDuration)

	time.Sleep(5 * time.Second) // so that the tables show the new pods
	_ = handleInstallationSuccess(rel, namespace) // prints its own error, and the pods are checked below
	printPodStatus(namespace, releaseName)

	// Readiness is verified on every upgrade, not only when --wait is passed.
	// It asks for success instead of a list of known failures, because
	// Kubernetes has hundreds of ways to leave a pod unready.
	if !skipVerify {
		if debug {
			pterm.Printf("Verifying resources are ready (timeout: %v)\n", timeout)
		}
		if err := verifyFinalReadiness(rel, timeout, oldPods, debug); err != nil {
			if podMonitor != nil {
				printUpgradeFailureDiagnostics(namespace, releaseName, podMonitor, atomic, err, debug)
			} else {
				describeFailedResources(namespace, releaseName)
				printReleaseResources(namespace, releaseName)
			}
			printErrorSummary("Pod not healthy", releaseName, namespace, chartRef, err)
			ai.AIExplainError(useAI, err.Error())
			return fmt.Errorf("upgrade failed: %w", err)
		}
	} else if debug {
		pterm.Println("Skipping readiness verification (--skip-verify)")
	}

	// Print total time
	totalDuration := time.Since(startTime).Round(time.Second)
	if skipVerify {
		fmt.Printf("\n⚠️  %s revision %d was applied in %s. Readiness was not checked (--skip-verify).\n", releaseName, rel.Version, totalDuration)
	} else {
		fmt.Printf("\n✅ %s revision %d is healthy in namespace %s (took %s)\n", releaseName, rel.Version, namespace, totalDuration)
	}

	return nil
}

// loadChart resolves both local and repo-based charts
// loadChart resolves both local, repo-based, and OCI charts
func loadChart(chartRef, repoURL, version string, debug bool) (*chart.Chart, error) {
	if debug {
		pterm.Printf("Resolving chart: %s\n", chartRef)
	}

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
		if debug {
			pterm.Printf("Loading local chart from: %s\n", absPath)
		}
		return loadChartFiles(absPath)
	}

	// Repo chart (repo/chart)
	settings := newSettings()
	chartPathOptions := action.ChartPathOptions{
		RepoURL: repoURL,
		Version: version,
	}

	if debug {
		pterm.Printf("Fetching chart %s from repo (version=%s, repo=%s)\n", chartRef, version, repoURL)
	}
	cp, err := chartPathOptions.LocateChart(chartRef, settings)
	if err != nil {
		return nil, fmt.Errorf("failed to locate chart %s: %w", chartRef, err)
	}

	if debug {
		pterm.Printf("Chart resolved to local path: %s\n", cp)
	}

	return loadChartFiles(cp)
}

func initActionConfig(namespace string, debug bool) (*action.Configuration, error) {
	actionConfig, err := newActionConfig(newSettings(), namespace, debug)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize helm config: %w", err)
	}
	return actionConfig, nil
}

func verifyReleaseExists(actionConfig *action.Configuration, releaseName, namespace string, debug bool) error {
	if debug {
		pterm.Printf("Checking if release %s exists in namespace %s\n", releaseName, namespace)
	}

	listAction := action.NewList(actionConfig)
	listAction.AllNamespaces = false
	listAction.All = true
	listAction.SetStateMask()

	listed, err := listAction.Run()
	if err != nil {
		if debug {
			pterm.Printf("Failed to list releases: %v\n", err)
		}
		return fmt.Errorf("failed to list releases: %w", err)
	}

	releases, err := v1Releases(listed)
	if err != nil {
		return err
	}

	if debug {
		pterm.Printf("Found %d releases total\n", len(releases))
	}

	found := false
	for _, r := range releases {
		if r.Name == releaseName && r.Namespace == namespace {
			found = true
			if debug {
				pterm.Printf("Release found: %s (status: %s, version: %d)\n",
					releaseName, r.Info.Status, r.Version)
			}
			break
		}
	}

	if !found {
		if debug {
			pterm.Printf("Release %s not found in namespace %s\n", releaseName, namespace)
			pterm.Printf("Available releases in namespace %s:\n", namespace)
			for _, r := range releases {
				if r.Namespace == namespace {
					pterm.Printf("  - %s (status: %s)\n", r.Name, r.Info.Status)
				}
			}
		}
		return fmt.Errorf("release %s not found in namespace %s", releaseName, namespace)
	}

	return nil
}

func loadAndMergeValuesWithSets(valuesFiles, setValues, setLiteralValues []string, debug bool) (map[string]interface{}, error) {
	if debug {
		pterm.Printf("Loading values from %d files\n", len(valuesFiles))
		pterm.Printf("Applying %d set values\n", len(setValues))
		pterm.Printf("Applying %d literal values\n", len(setLiteralValues))
	}

	resolvedFiles, err := resolveValuesPaths(valuesFiles, debug)
	if err != nil {
		return nil, err
	}

	vals := make(map[string]interface{})
	for i, f := range resolvedFiles {
		if debug {
			pterm.Printf("Reading values file %d: %s\n", i+1, f)
		}
		currentVals, err := common.ReadValuesFile(f)
		if err != nil {
			if debug {
				pterm.Printf("Error reading values file: %v\n", err)
			}
			return nil, fmt.Errorf("failed to read %s: %w", f, err)
		}
		vals = mergeMaps(vals, currentVals)
	}

	for i, set := range setValues {
		if debug {
			pterm.Printf("Applying set value %d: %s\n", i+1, set)
		}
		if err := strvals.ParseInto(set, vals); err != nil {
			if debug {
				pterm.Printf("Error parsing set value: %v\n", err)
			}
			return nil, fmt.Errorf("invalid --set value %s: %w", set, err)
		}
	}

	for i, setLiteral := range setLiteralValues {
		if debug {
			pterm.Printf("Applying literal value %d: %s\n", i+1, setLiteral)
		}
		if err := strvals.ParseIntoString(setLiteral, vals); err != nil {
			if debug {
				pterm.Printf("Error parsing literal value: %v\n", err)
			}
			return nil, fmt.Errorf("invalid --set-literal value %s: %w", setLiteral, err)
		}
	}

	if debug {
		pterm.Println("All values processed successfully")
	}

	return vals, nil
}

func resolveValuesPaths(valuesFiles []string, debug bool) ([]string, error) {
	var resolved []string
	for i, f := range valuesFiles {
		if debug {
			pterm.Printf("Resolving values file %d: %s\n", i+1, f)
		}
		absPath, err := filepath.Abs(f)
		if err != nil {
			if debug {
				pterm.Printf("Path resolution failed: %v\n", err)
			}
			return nil, fmt.Errorf("failed to resolve path %s: %w", f, err)
		}

		if _, err := os.Stat(absPath); err != nil {
			if debug {
				pterm.Printf("Values file not found: %v\n", err)
			}
			return nil, fmt.Errorf("values file not found: %s", absPath)
		}

		resolved = append(resolved, absPath)
		if debug {
			pterm.Printf("Resolved to: %s\n", absPath)
		}
	}
	return resolved, nil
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

	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
			return true
		}
	}

	return false
}

// Helper to determine if pod belongs to release - more flexible matching
func isPodFromRelease(pod corev1.Pod, releaseName string) bool {
	labels := pod.GetLabels()

	// Convert to lowercase for case-insensitive matching
	releaseNameLower := strings.ToLower(releaseName)
	podNameLower := strings.ToLower(pod.Name)

	// Strategy 1: Check app.kubernetes.io/instance label (standard Helm label)
	if instance, exists := labels["app.kubernetes.io/instance"]; exists {
		if strings.ToLower(instance) == releaseNameLower {
			return true
		}
	}

	// Strategy 2: Check for "release" label (common in older charts)
	if instance, exists := labels["release"]; exists {
		if strings.ToLower(instance) == releaseNameLower {
			return true
		}
	}

	// Strategy 3: Check if pod name contains release name
	if strings.Contains(podNameLower, releaseNameLower) {
		return true
	}

	// Strategy 4: Check for release in pod name pattern (common pattern: releaseName-*)
	pattern := regexp.MustCompile(fmt.Sprintf("^%s-[a-z0-9]+-[a-z0-9]+$", regexp.QuoteMeta(releaseNameLower)))
	if pattern.MatchString(podNameLower) {
		return true
	}

	// Strategy 5: Check for Helm-specific labels
	if heritage, exists := labels["heritage"]; exists && heritage == "Helm" {
		if instance, exists := labels["release"]; exists && strings.ToLower(instance) == releaseNameLower {
			return true
		}
	}

	return false
}

// Helper function to get pod events
func getPodEvents(clientset *kubernetes.Clientset, namespace, podName string) ([]corev1.Event, error) {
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
		fmt.Println("📭 No pods found for this release")
		return
	}

	fmt.Println("\n📊 Pods")
	table := pterm.TableData{{"POD NAME", "STATUS", "READY", "RESTARTS", "AGE"}}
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

// getKubectlLikeStatus returns status similar to kubectl get pods
// getKubectlLikeStatus returns status similar to kubectl get pods
func getKubectlLikeStatus(pod corev1.Pod) string {
	// This mimics kubectl's logic for the STATUS column

	// If pod is terminating
	if pod.DeletionTimestamp != nil && !pod.DeletionTimestamp.IsZero() {
		return "Terminating"
	}

	// Check pod phase first
	switch pod.Status.Phase {
	case corev1.PodPending:
		// Check for specific reasons in pending
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.State.Waiting != nil {
				// Special cases that indicate failure
				if cs.State.Waiting.Reason == "ImagePullBackOff" ||
					cs.State.Waiting.Reason == "ErrImagePull" ||
					cs.State.Waiting.Reason == "CrashLoopBackOff" {
					return cs.State.Waiting.Reason
				}
				return fmt.Sprintf("Pending:%s", cs.State.Waiting.Reason)
			}
		}
		return "Pending"

	case corev1.PodRunning:
		// Check if all containers are ready
		allReady := true
		waitingReason := ""
		for _, cs := range pod.Status.ContainerStatuses {
			if !cs.Ready {
				allReady = false
				if cs.State.Waiting != nil {
					waitingReason = cs.State.Waiting.Reason
				}
				break
			}
		}

		if allReady {
			// Check Ready condition
			for _, cond := range pod.Status.Conditions {
				if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
					return "Running"
				}
			}
			return "Running(NotReady)"
		} else if waitingReason != "" {
			return fmt.Sprintf("Running:%s", waitingReason)
		}
		return "Running"

	case corev1.PodSucceeded:
		// This is a SUCCESS state for Jobs and similar workloads
		return "Succeeded"

	case corev1.PodFailed:
		// Get termination reason
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.State.Terminated != nil {
				if cs.State.Terminated.Reason != "" {
					return fmt.Sprintf("Failed:%s", cs.State.Terminated.Reason)
				}
				if cs.State.Terminated.ExitCode != 0 {
					return fmt.Sprintf("Failed:ExitCode%d", cs.State.Terminated.ExitCode)
				}
			}
		}
		return "Failed"

	case corev1.PodUnknown:
		return "Unknown"

	default:
		return string(pod.Status.Phase)
	}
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

	var parts []string
	for i := range pods {
		pod := pods[i]
		if isPodReady(pod) || pod.Status.Phase == corev1.PodSucceeded {
			continue
		}

		reason := ""
		if clientset != nil {
			reason = getPodFailureReason(context.Background(), clientset, &pod)
		}

		// Prefer a specific cause when the message states one, and fall back to
		// the raw text otherwise so an unknown failure still reports something.
		detail := describeImagePullFailure(imageFromPullMessage(reason), reason)
		if detail == "" {
			detail = describePendingBlocker(reason)
		}
		if detail == "" {
			detail = reason
		}
		if detail == "" {
			detail = getKubectlLikeStatus(pod)
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", pod.Name, detail))
	}

	if len(parts) == 0 {
		return "workloads did not report ready in time"
	}
	return strings.Join(parts, "; ")
}
