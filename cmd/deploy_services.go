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
	"github.com/clouddrove/smurf/internal/notify"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/pterm/pterm"
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v2"
)

// serviceReport is the outcome of one service of "deploy --dir".
type serviceReport struct {
	Dir    string          `json:"dir"`
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// statusSkipped is the status of a service that needs one that failed.
const statusSkipped = "skipped"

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

// orderServices sorts the services by dependsOn in their smurf.yaml, and returns
// which of the others each one needs.
func orderServices(dirs []string) ([]string, map[string][]string, error) {
	dependsOn := map[string][]string{}
	for _, dir := range dirs {
		file := filepath.Join(dir, configs.FileName)
		data, err := os.ReadFile(file) // #nosec G304 -- the configuration of a chosen service
		if err != nil {
			return nil, nil, err
		}
		// Only this field: the rest can need variables that are checked later.
		var service struct {
			DependsOn []string `yaml:"dependsOn"`
		}
		if err := yaml.Unmarshal(data, &service); err != nil {
			return nil, nil, fmt.Errorf("cannot read %s: %w", file, err)
		}
		for _, need := range service.DependsOn {
			dependsOn[dir] = append(dependsOn[dir], filepath.Join(dir, need))
		}
	}
	return terraform.OrderDirs(dirs, dependsOn, false)
}

// deployServices runs smurf once per service, at most parallel at a time, and
// each after those it needs. If one of these is not done, it is skipped. Each
// gets its own process, so the credentials and settings that a smurf.yaml sets
// do not reach the next service. A failure does not stop the others.
func deployServices(ctx context.Context, smurf string, dirs []string, needs map[string][]string, args []string, parallel int, asJSON bool) (*servicesReport, error) {
	if parallel < 1 {
		return nil, fmt.Errorf("--parallel must be at least 1, got %d", parallel)
	}
	pterm.Info.Printfln("Services: %s", strings.Join(dirs, ", "))

	// Alone, a service prints as it goes: a CI system may stop a job that is
	// silent for long. Side by side, each is printed as one block.
	r := serviceRunner{needs: needs, slots: make(chan struct{}, parallel), services: map[string]*runningService{}}
	r.deploy = func(dir string, log io.Writer) serviceReport {
		return deployService(ctx, smurf, dir, args, asJSON, log)
	}
	for _, dir := range dirs {
		r.services[dir] = &runningService{done: make(chan struct{})}
	}
	if parallel > 1 {
		for _, dir := range dirs {
			go r.run(dir, &r.services[dir].log)
		}
	}

	report := &servicesReport{}
	var failed []string
	for _, dir := range dirs {
		s := r.services[dir]
		if parallel == 1 {
			pterm.Printfln("\n=== %s ===", dir)
			r.run(dir, os.Stdout)
		} else {
			<-s.done
			pterm.Printfln("\n=== %s ===\n%s", dir, strings.TrimRight(s.log.String(), "\n"))
		}
		report.Services = append(report.Services, s.report)
		if s.report.Status != result.StatusOK {
			failed = append(failed, dir)
		}
	}

	report.print()
	if len(failed) > 0 {
		return report, fmt.Errorf("%d of %d services are not deployed: %s", len(failed), len(dirs), strings.Join(failed, ", "))
	}
	return report, nil
}

func (r *servicesReport) print() {
	pterm.Println()
	for _, s := range r.Services {
		switch s.Status {
		case result.StatusOK:
			pterm.Success.Println(s.Dir)
		case statusSkipped:
			pterm.Warning.Printfln("%s: %s", s.Dir, s.Error)
		default:
			pterm.Error.Println(s.Dir)
		}
	}
}

// runningService is a service whose report can be read once done is closed.
type runningService struct {
	report serviceReport
	log    bytes.Buffer
	done   chan struct{}
}

// serviceRunner runs each service after those it needs, a few at a time.
type serviceRunner struct {
	needs    map[string][]string
	slots    chan struct{}
	services map[string]*runningService
	deploy   func(dir string, log io.Writer) serviceReport
}

func (r *serviceRunner) run(dir string, log io.Writer) {
	s := r.services[dir]
	defer close(s.done)
	for _, need := range r.needs[dir] {
		<-r.services[need].done
		if r.services[need].report.Status != result.StatusOK {
			s.report = serviceReport{Dir: dir, Status: statusSkipped, Error: "skipped, because " + need + " is not done"}
			_, _ = fmt.Fprintln(log, s.report.Error)
			return
		}
	}
	r.slots <- struct{}{}
	defer func() { <-r.slots }()
	s.report = r.deploy(dir, log)
}

func deployService(ctx context.Context, smurf, dir string, args []string, asJSON bool, log io.Writer) serviceReport {
	report := serviceReport{Dir: dir, Status: result.StatusOK}
	cmd := exec.CommandContext(ctx, smurf, args...) // #nosec G204 -- smurf itself, with the flags it was given
	cmd.Dir = dir
	// The step outputs have one value per name, which cannot describe several
	// services. -o json tells them apart. One Slack message is for all of them.
	cmd.Env = append(os.Environ(), "SMURF_OUTPUT_FILE=", "GITHUB_OUTPUT=", notify.WebhookVar+"=")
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
	dirs, needs, err := orderServices(dirs)
	if err != nil {
		return nil, err
	}
	if deployDryRun {
		needs = nil // nothing is deployed, so nothing has to wait or be skipped
	}
	smurf, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("failed to find the smurf program: %w", err)
	}
	report, err := deployServices(ctx, smurf, dirs, needs, serviceArgs(flags), deployParallel, deployOutputFormat == "json")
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
		if s.Status == statusSkipped {
			outcome = s.Error
		}
		rows = append(rows, []string{"`" + s.Dir + "`", outcome})
	}
	return "## " + icon + " Services\n\n" + ci.Table([]string{"Service", "Result"}, rows)
}
