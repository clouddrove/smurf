package helm

import (
	"strings"
	"testing"
	"time"

	"helm.sh/helm/v4/pkg/release/common"
	release "helm.sh/helm/v4/pkg/release/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestUpgradeWaitsForAnotherDeploy(t *testing.T) {
	useFakeHelm(t)
	cfg, err := initActionConfig("shop", false)
	if err != nil {
		t.Fatal(err)
	}
	add := func(version int, status common.Status, started time.Time) *release.Release {
		t.Helper()
		rel := &release.Release{Name: "web", Namespace: "shop", Version: version, Info: &release.Info{Status: status, LastDeployed: started}}
		if err := cfg.Releases.Create(rel); err != nil {
			t.Fatal(err)
		}
		return rel
	}
	add(1, common.StatusDeployed, time.Now())
	other := add(2, common.StatusPendingUpgrade, time.Now())

	time.AfterFunc(300*time.Millisecond, func() {
		done := *other
		done.Info = &release.Info{Status: common.StatusFailed}
		_ = cfg.Releases.Update(&done)
	})
	start := time.Now()
	if err := waitForTurn(cfg, "web", "shop", time.Minute); err != nil || time.Since(start) < 300*time.Millisecond {
		t.Errorf("waited %s: %v", time.Since(start), err)
	}

	add(3, common.StatusPendingUpgrade, time.Now().Add(-time.Hour))
	if err := waitForTurn(cfg, "web", "shop", time.Minute); err == nil || !strings.Contains(err.Error(), "selm rollback web 1 -n shop") {
		t.Errorf("a deploy that was killed: %v", err)
	}
	if err := waitForTurn(cfg, "none", "shop", time.Minute); err != nil {
		t.Errorf("no release: %v", err)
	}
}

func TestStartedLately(t *testing.T) {
	pod := func(started, ready time.Duration) corev1.Pod {
		ago := func(d time.Duration) metav1.Time { return metav1.NewTime(time.Now().Add(-d)) }
		return corev1.Pod{Status: corev1.PodStatus{
			Phase:             corev1.PodRunning,
			Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue, LastTransitionTime: ago(ready)}},
			ContainerStatuses: []corev1.ContainerStatus{{State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: ago(started)}}}},
		}}
	}
	for _, tc := range []struct {
		name string
		pod  corev1.Pod
		want bool
	}{
		{"old", pod(time.Hour, time.Hour), false},
		{"new", pod(time.Second, time.Second), true},
		{"restarted", pod(time.Second, time.Hour), true},
		{"ready again", pod(time.Hour, time.Second), true},
		{"nothing known", corev1.Pod{}, true},
		{"finished", corev1.Pod{Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}, false},
	} {
		if got := startedLately(tc.pod); got != tc.want {
			t.Errorf("%s: got %t", tc.name, got)
		}
	}
}
