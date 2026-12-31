// Package mcpserver exposes smurf's read-only checks to AI agents over the
// Model Context Protocol. Nothing here changes infrastructure: applying,
// upgrading and deploying stay with a person or a pipeline.
package mcpserver

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/clouddrove/smurf/internal/docker"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/clouddrove/smurf/internal/redact"
	"github.com/clouddrove/smurf/internal/terraform"
)

const (
	// Plans of large roots and first-time image scans take minutes.
	slowTimeout = 15 * time.Minute
	fastTimeout = time.Minute

	// maxItems keeps one result from filling an agent's context.
	maxItems = 200
)

const instructions = `smurf inspects Terraform, Helm and container images. Every tool is read-only.
To investigate a failed deploy, call helm_status first: unhealthy_pods holds the cause.
helm_status.helm_status can be "deployed" while pods are failing, so check unhealthy_pods too.
Tools use the current kubeconfig context and cloud credentials of the machine running smurf.
Before proposing an upgrade, call helm_diff to see what it would change.
There is no tool to apply or deploy. Propose the smurf command and let a person run it.`

type planInput struct {
	Dir      string   `json:"dir" jsonschema:"directory of the Terraform root module, already initialised with smurf stf init"`
	VarFiles []string `json:"var_files,omitempty" jsonschema:"variable files, relative to where smurf runs"`
	Targets  []string `json:"targets,omitempty" jsonschema:"limit the plan to these resource addresses"`
	Destroy  bool     `json:"destroy,omitempty" jsonschema:"plan the removal of everything instead"`
}

type driftInput struct {
	Dir string `json:"dir" jsonschema:"directory of the Terraform root module, already initialised with smurf stf init"`
}

type planOutput struct {
	terraform.PlanReport
	Omitted int `json:"omitted" jsonschema:"changes left out to keep the result short; summary counts them all"`
}

type statusInput struct {
	Release   string `json:"release" jsonschema:"Helm release name"`
	Namespace string `json:"namespace" jsonschema:"namespace of the release"`
}

type diffInput struct {
	Release     string   `json:"release" jsonschema:"Helm release name"`
	Namespace   string   `json:"namespace" jsonschema:"namespace of the release"`
	Chart       string   `json:"chart" jsonschema:"chart directory such as ./chart, repo/name, or an oci:// reference; paths are relative to where smurf runs"`
	ValuesFiles []string `json:"values_files,omitempty" jsonschema:"values files of the upgrade, in the same order"`
	Set         []string `json:"set,omitempty" jsonschema:"overrides of the upgrade, each as key=value"`
	SetLiteral  []string `json:"set_literal,omitempty" jsonschema:"overrides whose value is always a string, each as key=value"`
	RepoURL     string   `json:"repo_url,omitempty" jsonschema:"chart repository URL"`
	Version     string   `json:"version,omitempty" jsonschema:"chart version"`
	Kustomize   string   `json:"kustomize,omitempty" jsonschema:"directory of a Kustomize component that the upgrade uses"`
}

type diffOutput struct {
	helm.DiffReport
	Omitted int `json:"omitted" jsonschema:"changes left out to keep the result short; summary counts them all"`
}

type listInput struct {
	Namespace string `json:"namespace,omitempty" jsonschema:"leave empty for all namespaces"`
}

type listOutput struct {
	Releases []helm.ReleaseSummary `json:"releases"`
	Omitted  int                   `json:"omitted"`
}

type scanInput struct {
	Image string `json:"image" jsonschema:"image reference, such as ghcr.io/acme/api:v1"`
}

// New builds the server.
func New(version string) *mcp.Server {
	s := mcp.NewServer(
		&mcp.Implementation{Name: "smurf", Title: "Smurf", Version: version},
		&mcp.ServerOptions{Instructions: instructions},
	)

	add(s, "terraform_plan", "Show what terraform apply would change: each resource, its action and the reason. Attribute values are left out because they can hold secrets.", slowTimeout,
		func(ctx context.Context, in planInput) (planOutput, error) {
			return plan(ctx, terraform.PlanOptions{Dir: in.Dir, VarFiles: in.VarFiles, Targets: in.Targets, Destroy: in.Destroy})
		})
	add(s, "terraform_drift", "Check whether real infrastructure still matches the Terraform configuration.", slowTimeout,
		func(ctx context.Context, in driftInput) (planOutput, error) {
			return plan(ctx, terraform.PlanOptions{Dir: in.Dir})
		})
	add(s, "helm_status", "Show a Helm release and every unhealthy pod with the reason it is unhealthy. Use this to find out why a deploy failed.", fastTimeout,
		func(_ context.Context, in statusInput) (*helm.ReleaseReport, error) {
			report := helm.NewReleaseReport(in.Namespace, in.Release)
			if report.Revision == 0 {
				// The report is best effort, but here there is nothing to report.
				return nil, errors.New("release not found in that namespace, or the cluster is unreachable; helm_list shows what exists")
			}
			return report, nil
		})
	add(s, "helm_list", "List Helm releases with their status, chart version and revision.", fastTimeout,
		func(_ context.Context, in listInput) (listOutput, error) {
			releases, err := helm.Releases(in.Namespace)
			kept, omitted := limit(releases)
			return listOutput{Releases: kept, Omitted: omitted}, err
		})
	add(s, "helm_diff", "Show what smurf selm upgrade would change in a release: each object, its action and a diff. Secret values are masked. Pass the same chart and values as for the upgrade.", fastTimeout,
		func(ctx context.Context, in diffInput) (diffOutput, error) {
			if in.Release == "" || in.Namespace == "" || in.Chart == "" {
				return diffOutput{}, errors.New("release, namespace and chart are required")
			}
			report, err := helm.DiffRelease(ctx, helm.DiffOptions{
				Release: in.Release, Chart: in.Chart, Namespace: in.Namespace,
				ValuesFiles: in.ValuesFiles, Set: in.Set, SetLiteral: in.SetLiteral,
				RepoURL: in.RepoURL, Version: in.Version, Kustomize: in.Kustomize,
			})
			if err != nil {
				return diffOutput{}, err
			}
			out := diffOutput{DiffReport: *report}
			out.Changes, out.Omitted = limit(report.Changes)
			return out, nil
		})
	add(s, "docker_scan", "Scan a container image for known vulnerabilities, most severe first, with the version that fixes each one.", slowTimeout,
		func(ctx context.Context, in scanInput) (*docker.ScanReport, error) {
			return docker.ScanImage(ctx, in.Image)
		})
	return s
}

// add registers a read-only tool. Going through one function means no tool can
// miss the annotation, the timeout or the redaction.
func add[In, Out any](s *mcp.Server, name, description string, timeout time.Duration, fn func(context.Context, In) (Out, error)) {
	mcp.AddTool(s, &mcp.Tool{
		Name: name, Description: description,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		type outcome struct {
			out Out
			err error
		}
		// Helm calls take no context, so the timeout is enforced here as well.
		done := make(chan outcome, 1)
		go func() {
			out, err := fn(ctx, in)
			done <- outcome{out, err}
		}()

		var zero Out
		select {
		case <-ctx.Done():
			return nil, zero, errors.New("timed out or cancelled before finishing; the result is unknown")
		case r := <-done:
			if r.err != nil {
				return nil, zero, errors.New(redact.Secrets(r.err.Error()))
			}
			return nil, r.out, nil
		}
	})
}

func plan(ctx context.Context, opts terraform.PlanOptions) (planOutput, error) {
	if opts.Dir == "" {
		return planOutput{}, errors.New("dir is required")
	}
	report, err := terraform.PlanChanges(ctx, opts)
	if err != nil {
		return planOutput{}, err
	}
	out := planOutput{PlanReport: *report}
	out.Changes, out.Omitted = limit(report.Changes)
	return out, nil
}

func limit[T any](items []T) ([]T, int) {
	if items == nil {
		return []T{}, 0
	}
	if len(items) <= maxItems {
		return items, 0
	}
	return items[:maxItems], len(items) - maxItems
}

// Serve talks MCP over the given streams until the client disconnects.
func Serve(ctx context.Context, version string, in io.ReadCloser, out io.WriteCloser) error {
	helm.ReadOnly = true
	return New(version).Run(ctx, &mcp.IOTransport{Reader: in, Writer: out})
}
