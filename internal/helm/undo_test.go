package helm

import (
	"errors"
	"strings"
	"testing"
	"time"

	"helm.sh/helm/v4/pkg/action"
	"helm.sh/helm/v4/pkg/release/common"
	release "helm.sh/helm/v4/pkg/release/v1"
	"helm.sh/helm/v4/pkg/storage/driver"
)

func TestUndo(t *testing.T) {
	cause := errors.New("pod crashed")
	for name, tc := range map[string]struct {
		before []common.Status
		want   string
		last   common.Status // of the newest revision, empty when the release is gone
	}{
		"first install":        {nil, "removed again", ""},
		"after a failed one":   {[]common.Status{common.StatusSuperseded, common.StatusFailed}, "Rolled back to revision 1", common.StatusDeployed},
		"only failures so far": {[]common.Status{common.StatusFailed}, "removed again", ""},
	} {
		t.Run(name, func(t *testing.T) {
			useFakeHelm(t)
			cfg, broken := brokenRelease(t, tc.before)
			err := undo(cfg, broken, time.Second, cause)
			if !errors.Is(err, cause) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
			version, status := newest(t, cfg)
			if status != tc.last || (status != "" && version != len(tc.before)+2) {
				t.Errorf("newest revision is %d, %q", version, status)
			}
			if err := undoIf(false, cfg, broken, time.Second, cause); err != cause {
				t.Errorf("without --atomic: %v", err)
			}
		})
	}
}

// brokenRelease stores the earlier revisions, and one more that Helm calls deployed.
func brokenRelease(t *testing.T, before []common.Status) (*action.Configuration, *release.Release) {
	t.Helper()
	cfg, err := initActionConfig("shop", false)
	if err != nil {
		t.Fatal(err)
	}
	var broken *release.Release
	for i, status := range append(before, common.StatusDeployed) {
		broken = &release.Release{Name: "web", Namespace: "shop", Version: i + 1, Info: &release.Info{Status: status}}
		if err := cfg.Releases.Create(broken); err != nil {
			t.Fatal(err)
		}
	}
	return cfg, broken
}

// newest returns the last revision and its status, empty when the release is gone.
func newest(t *testing.T, cfg *action.Configuration) (int, common.Status) {
	t.Helper()
	last, err := cfg.Releases.Last("web")
	if errors.Is(err, driver.ErrReleaseNotFound) {
		return 0, ""
	}
	if err != nil {
		t.Fatal(err)
	}
	rel, err := v1Release(last)
	if err != nil {
		t.Fatal(err)
	}
	return rel.Version, rel.Info.Status
}
