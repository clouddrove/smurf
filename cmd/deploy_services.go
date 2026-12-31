package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/ci"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/pterm/pterm"
	"github.com/spf13/pflag"
)

// serviceReport is the outcome of one service of "deploy --dir".
type serviceReport struct {
	Dir    string          `json:"dir"`
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type servicesReport struct {
	Services []serviceReport `json:"services"`
}

// serviceDirs resolves --dir to the directories that hold a smurf.yaml. A glob
// passes over the others, but naming one without the file is an error.
func serviceDirs(patterns []string) ([]string, error) {
	var dirs []string
	for _, pattern := range patterns {
		matches, err := matchServices(pattern)
		if err != nil {
			return nil, err
		}
		for _, dir := range matches {
			// A service named twice must not be deployed twice.
			if !slices.Contains(dirs, dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs, nil
}

func matchServices(pattern string) ([]string, error) {
	matches := []string{pattern}
	if _, err := os.Stat(pattern); err != nil {
		if matches, err = filepath.Glob(pattern); err != nil {
			return nil, fmt.Errorf("invalid pattern %q: %w", pattern, err)
		}
	}
	var services []string
	for _, dir := range matches {
		if _, err := os.Stat(filepath.Join(dir, configs.FileName)); err == nil {
			services = append(services, filepath.Clean(dir))
		}
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("no directory with a %s matches %q", configs.FileName, pattern)
	}
	return services, nil
}

// serviceArgs repeats the flags that were given, except those about the choice
// of services.
func serviceArgs(flags *pflag.FlagSet) []string {
	args := []string{"deploy"}
	flags.Visit(func(f *pflag.Flag) {
		if f.Name != "dir" && f.Name != "parallel" {
			args = append(args, "--"+f.Name+"="+f.Value.String())
		}
	})
	return args
}

// deployServices runs smurf once per service, at most parallel at a time. Each
// gets its own process, so the credentials and settings that a smurf.yaml sets
// do not reach the next service. A failure does not stop the others.
func deployServices(ctx context.Context, smurf string, dirs, args []string, parallel int, asJSON bool) (*servicesReport, error) {
	if parallel < 1 {
		return nil, fmt.Errorf("--parallel must be at least 1, got %d", parallel)
	}
	pterm.Info.Printfln("Services: %s", strings.Join(dirs, ", "))

	// Alone, a service prints as it goes: a CI system may stop a job that is
	// silent for long. Side by side, each is printed as one block.
	slots := make(chan struct{}, parallel)
	done := make([]chan serviceReport, len(dirs))
	logs := make([]bytes.Buffer, len(dirs))
	for i, dir := range dirs {
		if parallel == 1 {
			break
		}
		done[i] = make(chan serviceReport, 1)
		go func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			done[i] <- deployService(ctx, smurf, dir, args, asJSON, &logs[i])
		}()
	}

	report := &servicesReport{}
	var failed []string
	for i, dir := range dirs {
		var service serviceReport
		if parallel == 1 {
			pterm.Printfln("\n=== %s ===", dir)
			service = deployService(ctx, smurf, dir, args, asJSON, os.Stdout)
		} else {
			service = <-done[i]
			pterm.Printfln("\n=== %s ===\n%s", dir, strings.TrimRight(logs[i].String(), "\n"))
		}
		report.Services = append(report.Services, service)
		if service.Status != result.StatusOK {
			failed = append(failed, dir)
		}
	}

	pterm.Println()
	for _, s := range report.Services {
		if s.Status == result.StatusOK {
			pterm.Success.Println(s.Dir)
		} else {
			pterm.Error.Println(s.Dir)
		}
	}
	if len(failed) > 0 {
		return report, fmt.Errorf("%d of %d services failed: %s", len(failed), len(dirs), strings.Join(failed, ", "))
	}
	return report, nil
}

func deployService(ctx context.Context, smurf, dir string, args []string, asJSON bool, log io.Writer) serviceReport {
	report := serviceReport{Dir: dir, Status: result.StatusOK}
	cmd := exec.CommandContext(ctx, smurf, args...) // #nosec G204 -- smurf itself, with the flags it was given
	cmd.Dir = dir
	// The step outputs have one value per name, which cannot describe several
	// services. -o json tells them apart.
	cmd.Env = append(os.Environ(), "SMURF_OUTPUT_FILE=", "GITHUB_OUTPUT=")
	var stdout bytes.Buffer
	cmd.Stdout, cmd.Stderr = log, log
	if asJSON {
		cmd.Stdout = &stdout
	}
	err := cmd.Run()
	if err != nil {
		report.Status, report.Error = result.StatusError, err.Error()
	}
	if !asJSON {
		return report
	}

	var doc struct {
		Data  json.RawMessage `json:"data"`
		Error string          `json:"error"`
	}
	if jsonErr := json.Unmarshal(stdout.Bytes(), &doc); jsonErr != nil {
		report.Status = result.StatusError
		report.Error = errors.Join(err, errors.New("the service printed no result")).Error()
		return report
	}
	report.Data = doc.Data
	if doc.Error != "" {
		report.Error = doc.Error
	}
	return report
}

// runDeployServices is "deploy --dir".
func runDeployServices(ctx context.Context, flags *pflag.FlagSet) (*servicesReport, error) {
	dirs, err := serviceDirs(deployDirs)
	if err != nil {
		return nil, err
	}
	smurf, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("failed to find the smurf program: %w", err)
	}
	report, err := deployServices(ctx, smurf, dirs, serviceArgs(flags), deployParallel, deployOutputFormat == "json")
	if report != nil && ci.SummaryEnabled() {
		ci.Summary(report.summary())
	}
	return report, err
}

func (r *servicesReport) summary() string {
	icon := "✅"
	var rows [][]string
	for _, s := range r.Services {
		outcome := "done" // deployed, or skipped by --changed-since
		if s.Status != result.StatusOK {
			icon, outcome = "❌", "failed"
		}
		rows = append(rows, []string{"`" + s.Dir + "`", outcome})
	}
	return "## " + icon + " Services\n\n" + ci.Table([]string{"Service", "Result"}, rows)
}
