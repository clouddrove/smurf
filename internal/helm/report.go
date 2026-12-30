package helm

import (
	"context"
	"fmt"
	"time"

	"helm.sh/helm/v4/pkg/action"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ReleaseReport describes a release after an install or upgrade.
type ReleaseReport struct {
	Release   string `json:"release"`
	Namespace string `json:"namespace"`
	Revision  int    `json:"revision,omitempty"`
	// HelmStatus is what Helm recorded. It can be "deployed" while the pods are
	// failing, so callers should decide on the document status instead.
	HelmStatus   string `json:"helm_status,omitempty"`
	Chart        string `json:"chart,omitempty"`
	ChartVersion string `json:"chart_version,omitempty"`
	AppVersion   string `json:"app_version,omitempty"`
	// UnhealthyPods is null, not empty, when the pods could not be listed. An
	// empty list would claim they had been checked and were fine.
	UnhealthyPods []PodFailure `json:"unhealthy_pods"`
}

// NewReleaseReport looks up the current state of a release. Lookups are best
// effort: the report often describes a failure whose cause is that the cluster
// cannot be reached, and that must not replace the original error.
func NewReleaseReport(namespace, releaseName string) *ReleaseReport {
	report := &ReleaseReport{Release: releaseName, Namespace: namespace}
	if releaseName == "" {
		return report
	}

	if failures, err := releasePodFailures(namespace, releaseName); err == nil {
		report.UnhealthyPods = failures
	}

	actionConfig, err := initActionConfig(namespace, false)
	if err != nil {
		return report
	}
	found, err := action.NewGet(actionConfig).Run(releaseName)
	if err != nil {
		return report
	}
	rel, err := v1Release(found)
	if err != nil {
		return report
	}
	report.Revision = rel.Version
	if rel.Info != nil {
		report.HelmStatus = rel.Info.Status.String()
	}
	if rel.Chart != nil && rel.Chart.Metadata != nil {
		report.Chart = rel.Chart.Metadata.Name
		report.ChartVersion = rel.Chart.Metadata.Version
		report.AppVersion = rel.Chart.Metadata.AppVersion
	}
	return report
}

// releasePodFailures lists the unhealthy pods of a release with the reason
// each one is unhealthy. It returns a non-nil slice when the lookup succeeds.
func releasePodFailures(namespace, releaseName string) ([]PodFailure, error) {
	clientset, err := getKubeClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	podList, err := clientset.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: fmt.Sprintf(appKubernets, releaseName),
	})
	if err != nil {
		return nil, err
	}
	failures := collectPodFailures(ctx, podList.Items, func(c context.Context, p *corev1.Pod) string {
		return getPodFailureReason(c, clientset, p)
	})
	if failures == nil {
		failures = []PodFailure{}
	}
	return failures, nil
}

// ReleaseSummary is one line of a release listing.
type ReleaseSummary struct {
	Release      string `json:"release"`
	Namespace    string `json:"namespace"`
	Revision     int    `json:"revision"`
	HelmStatus   string `json:"helm_status"`
	Chart        string `json:"chart"`
	ChartVersion string `json:"chart_version"`
	Updated      string `json:"updated"`
}

// Releases lists releases without printing. An empty namespace means all.
func Releases(namespace string) ([]ReleaseSummary, error) {
	actionConfig, err := initActionConfig(namespace, false)
	if err != nil {
		return nil, err
	}
	list := action.NewList(actionConfig)
	list.AllNamespaces = namespace == ""
	list.StateMask = action.ListAll
	found, err := list.Run()
	if err != nil {
		return nil, fmt.Errorf("failed to list releases: %w", err)
	}
	releases, err := v1Releases(found)
	if err != nil {
		return nil, err
	}
	out := make([]ReleaseSummary, 0, len(releases))
	for _, rel := range releases {
		s := ReleaseSummary{Release: rel.Name, Namespace: rel.Namespace, Revision: rel.Version}
		if rel.Info != nil {
			s.HelmStatus = rel.Info.Status.String()
			s.Updated = rel.Info.LastDeployed.UTC().Format(time.RFC3339)
		}
		if rel.Chart != nil && rel.Chart.Metadata != nil {
			s.Chart, s.ChartVersion = rel.Chart.Metadata.Name, rel.Chart.Metadata.Version
		}
		out = append(out, s)
	}
	return out, nil
}
