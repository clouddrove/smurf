package docker

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestParseScan_MostSevereFirstAndCapped(t *testing.T) {
	low := strings.Repeat(`{"VulnerabilityID":"CVE-L","Severity":"LOW","PkgName":"a"},`, maxFindings+5)
	raw := fmt.Sprintf(`{"Results":[{"Vulnerabilities":[%s{"VulnerabilityID":"CVE-C","Severity":"CRITICAL","PkgName":"openssl","FixedVersion":"3.1"}]},{"Target":"app"}]}`, low)

	r, err := parseScan("app:v1", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if r.Findings[0].ID != "CVE-C" || r.Findings[0].FixedVersion != "3.1" {
		t.Errorf("first finding = %+v, want the critical one", r.Findings[0])
	}
	if len(r.Findings) != maxFindings || r.Omitted != 6 || r.Counts["LOW"] != maxFindings+5 {
		t.Errorf("findings=%d omitted=%d counts=%v", len(r.Findings), r.Omitted, r.Counts)
	}
}

func TestScanImage_RejectsFlags(t *testing.T) {
	for _, image := range []string{"", "--config=/etc/passwd"} {
		if _, err := ScanImage(context.Background(), image); err == nil {
			t.Errorf("ScanImage(%q) should be rejected", image)
		}
	}
}
