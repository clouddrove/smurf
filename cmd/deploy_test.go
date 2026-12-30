package cmd

import (
	"reflect"
	"testing"
)

// deploy wrote the new image tag into selm.fileName but never passed that file
// to Helm, so the release kept its old image.
func TestHelmValuesFiles(t *testing.T) {
	for name, tc := range map[string]struct {
		chart, values string
		want          []string
	}{
		"chart defaults are read by Helm": {"./chart", "chart/values.yaml", nil},
		"absolute chart path":             {"/srv/chart", "/srv/chart/values.yaml", nil},
		"custom file is passed":           {"./chart", "prod.yaml", []string{"prod.yaml"}},
		"file beside the chart is passed": {"./charts/api", "charts/values.yaml", []string{"charts/values.yaml"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := helmValuesFiles(tc.chart, tc.values); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("helmValuesFiles(%q, %q) = %v, want %v", tc.chart, tc.values, got, tc.want)
			}
		})
	}
}
