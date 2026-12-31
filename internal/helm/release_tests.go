package helm

import (
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
	release "helm.sh/helm/v4/pkg/release/v1"

	"github.com/clouddrove/smurf/internal/ai"
)

// TestReport is the outcome of the tests that a chart brings.
type TestReport struct {
	Release   string       `json:"release"`
	Namespace string       `json:"namespace"`
	Tests     []TestResult `json:"tests"`
}

// TestResult is one test. Status is Succeeded, Failed, Running or Unknown.
type TestResult struct {
	Name    string  `json:"name"`
	Status  string  `json:"status"`
	Seconds float64 `json:"seconds"`
}

// RunTests runs the test hooks of a deployed release, and prints what their
// pods logged. A test that fails is an error, and ends the run.
func RunTests(name, namespace string, timeout time.Duration, useAI bool) (*TestReport, error) {
	report := &TestReport{Release: name, Namespace: namespace, Tests: []TestResult{}}
	cfg, err := initActionConfig(namespace, false)
	if err != nil {
		return report, err
	}
	last, err := cfg.Releases.Last(name)
	if err != nil {
		return report, fmt.Errorf("release %s in namespace %s: %w", name, namespace, err)
	}
	rel, err := v1Release(last)
	if err != nil {
		return report, err
	}
	if !slices.ContainsFunc(rel.Hooks, isTest) {
		pterm.Warning.WithWriter(os.Stderr).Printfln("The chart of %s has no tests: no object with the annotation helm.sh/hook: test.", name)
		return report, nil
	}

	pterm.Info.Printfln("Testing release %s in namespace %s...", name, namespace)
	client := action.NewReleaseTesting(cfg)
	client.Namespace = namespace
	client.Timeout = timeout
	tested, shutdown, runErr := client.Run(name)
	if rel, err := v1Release(tested); err == nil && rel != nil {
		report.add(rel)
		if err := client.GetPodLogs(os.Stdout, rel); err != nil {
			pterm.Warning.WithWriter(os.Stderr).Printfln("The logs of the tests could not be read: %v", err)
		}
	}
	report.print()
	// Now Helm may delete the pods, as the logs are read.
	if err := shutdown(); err != nil && runErr == nil {
		runErr = err
	}
	if runErr != nil {
		ai.AIExplainError(useAI, runErr.Error())
		return report, fmt.Errorf("the tests of %s failed: %w", name, runErr)
	}
	return report, nil
}

func isTest(h *release.Hook) bool { return slices.Contains(h.Events, release.HookTest) }

func (r *TestReport) add(rel *release.Release) {
	for _, h := range rel.Hooks {
		if !isTest(h) {
			continue
		}
		result := TestResult{Name: h.Name, Status: "not run"}
		if !h.LastRun.StartedAt.IsZero() {
			result.Status = string(h.LastRun.Phase)
			if !h.LastRun.CompletedAt.IsZero() {
				result.Seconds = h.LastRun.CompletedAt.Sub(h.LastRun.StartedAt).Round(100 * time.Millisecond).Seconds()
			}
		}
		r.Tests = append(r.Tests, result)
	}
}

func (r *TestReport) print() {
	fmt.Println()
	for _, t := range r.Tests {
		line := fmt.Sprintf("%-10s %s (%gs)", t.Status, t.Name, t.Seconds)
		switch t.Status {
		case string(release.HookPhaseSucceeded):
			line = pterm.Green("✓ " + line)
		case string(release.HookPhaseFailed):
			line = pterm.Red("✗ " + line)
		default:
			line = pterm.Yellow("• " + line)
		}
		fmt.Println(line)
	}
}
