package helm

import (
	"encoding/json"
	"strings"
	"testing"
)

// "Not checked" and "checked, all healthy" must stay distinguishable, or a
// reader takes an unreachable cluster for a healthy release.
func TestReleaseReport_UncheckedPodsAreNull(t *testing.T) {
	unchecked, err := json.Marshal(NewReleaseReport("prod", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unchecked), `"unhealthy_pods":null`) {
		t.Errorf("unchecked pods should be null: %s", unchecked)
	}

	checked, err := json.Marshal(ReleaseReport{UnhealthyPods: []PodFailure{{Name: "api", Status: "Pending", Reason: "no node fits"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(checked), `{"name":"api","status":"Pending","reason":"no node fits"}`) {
		t.Errorf("unexpected pod encoding: %s", checked)
	}
}
