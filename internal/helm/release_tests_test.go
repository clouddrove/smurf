package helm

import (
	"testing"
	"time"

	"helm.sh/helm/v4/pkg/release/common"
	release "helm.sh/helm/v4/pkg/release/v1"
)

func TestRunTestsReport(t *testing.T) {
	useFakeHelm(t)
	cfg, err := initActionConfig("shop", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Releases.Create(&release.Release{Name: "web", Namespace: "shop", Version: 1, Info: &release.Info{Status: common.StatusDeployed}}); err != nil {
		t.Fatal(err)
	}
	if got, err := RunTests("web", "shop", time.Second, false); err != nil || len(got.Tests) != 0 {
		t.Errorf("a chart without tests: %+v, %v", got, err)
	}
	if _, err := RunTests("nope", "shop", time.Second, false); err == nil {
		t.Error("a release that does not exist has passed")
	}

	start := time.Now()
	hook := func(name string, event release.HookEvent, run release.HookExecution) *release.Hook {
		return &release.Hook{Name: name, Events: []release.HookEvent{event}, LastRun: run}
	}
	report := &TestReport{}
	report.add(&release.Release{Hooks: []*release.Hook{
		hook("migrate", release.HookPreUpgrade, release.HookExecution{}),
		hook("bad", release.HookTest, release.HookExecution{StartedAt: start, CompletedAt: start.Add(2 * time.Second), Phase: release.HookPhaseFailed}),
		hook("after", release.HookTest, release.HookExecution{}),
	}})
	want := []TestResult{{"bad", "Failed", 2}, {"after", "not run", 0}}
	if len(report.Tests) != 2 || report.Tests[0] != want[0] || report.Tests[1] != want[1] {
		t.Errorf("got %+v", report.Tests)
	}
}
