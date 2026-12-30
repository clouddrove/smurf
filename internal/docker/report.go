package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// maxFindings keeps a scan of an old base image, which can list thousands of
// findings, small enough to read. Counts always cover everything.
const maxFindings = 50

// ScanReport summarises a vulnerability scan, most severe findings first.
type ScanReport struct {
	Image    string         `json:"image"`
	Counts   map[string]int `json:"counts" jsonschema:"number of vulnerabilities by severity"`
	Findings []Finding      `json:"findings"`
	Omitted  int            `json:"omitted" jsonschema:"findings left out to keep the report short"`
	// Warning is set when an empty result does not mean the image is safe.
	Warning string `json:"warning,omitempty" jsonschema:"if set, the scan is incomplete: do not report the image as safe"`
}

// Finding is one vulnerable package. An empty FixedVersion means no fix exists.
type Finding struct {
	ID               string `json:"id"`
	Severity         string `json:"severity"`
	Package          string `json:"package"`
	InstalledVersion string `json:"installed_version"`
	FixedVersion     string `json:"fixed_version,omitempty"`
}

var severityRank = map[string]int{"CRITICAL": 0, "HIGH": 1, "MEDIUM": 2, "LOW": 3, "UNKNOWN": 4}

// ScanImage scans an image with trivy and returns a summary.
func ScanImage(ctx context.Context, image string) (*ScanReport, error) {
	// A value starting with "-" would be read by trivy as a flag.
	if image == "" || strings.HasPrefix(image, "-") {
		return nil, fmt.Errorf("invalid image name %q", image)
	}
	var stderr bytes.Buffer
	// Using the trivy on the PATH is intended: smurf wraps the tools the user has
	// installed, and Go refuses a match in the current directory.
	cmd := exec.CommandContext(ctx, "trivy", "image", "--quiet", "--scanners", "vuln", "--format", "json", image) // #nosec G204 // NOSONAR -- fixed binary, image checked above
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New("trivy is not installed or not in PATH")
	}
	if err != nil {
		return nil, fmt.Errorf("trivy scan failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseScan(image, out)
}

func parseScan(image string, raw []byte) (*ScanReport, error) {
	var doc struct {
		Metadata struct {
			OS struct {
				Family, Name string
				EOSL         bool
			}
		}
		Results []struct {
			Vulnerabilities []struct {
				VulnerabilityID, Severity, PkgName, InstalledVersion, FixedVersion string
			}
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("failed to read trivy output: %w", err)
	}

	report := &ScanReport{Image: image, Counts: map[string]int{}, Findings: []Finding{}}
	if os := doc.Metadata.OS; os.EOSL {
		report.Warning = fmt.Sprintf("%s %s is end of life and gets no security updates, so vulnerabilities may be missing from this report; move to a supported base image", os.Family, os.Name)
	}
	for _, r := range doc.Results {
		for _, v := range r.Vulnerabilities {
			report.Counts[v.Severity]++
			report.Findings = append(report.Findings, Finding{
				ID: v.VulnerabilityID, Severity: v.Severity, Package: v.PkgName,
				InstalledVersion: v.InstalledVersion, FixedVersion: v.FixedVersion,
			})
		}
	}
	sort.SliceStable(report.Findings, func(i, j int) bool {
		return severityRank[report.Findings[i].Severity] < severityRank[report.Findings[j].Severity]
	})
	if n := len(report.Findings); n > maxFindings {
		report.Omitted = n - maxFindings
		report.Findings = report.Findings[:maxFindings]
	}
	return report, nil
}
