package docker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/clouddrove/smurf/internal/utils"
	"github.com/pterm/pterm"
)

// ScanOptions configures Trivy.
type ScanOptions struct {
	Format        string // table (default), json or sarif
	FailOn        string // lowest severity that fails the scan; empty never fails
	IgnoreUnfixed bool   // leave out vulnerabilities that have no fix yet
}

// Exit codes smurf asks trivy to use, to tell findings from a failed scan.
const (
	exitFindings  = 10
	exitEndOfLife = 11
)

// severitiesFrom lists the severities at or above lowest, the way trivy wants them.
func severitiesFrom(lowest string) (string, error) {
	all := []string{"CRITICAL", "HIGH", "MEDIUM", "LOW"}
	for i, s := range all {
		if strings.EqualFold(s, lowest) {
			return strings.Join(all[:i+1], ","), nil
		}
	}
	return "", fmt.Errorf("invalid severity %q: must be one of critical, high, medium, low", lowest)
}

// Trivy scans an image and prints the result. For json and sarif the document
// is the only thing on stdout. With FailOn set, findings at or above that
// severity return an error after the result is printed.
func Trivy(dockerImage string, opts ScanOptions, useAI bool) error {
	isTable := opts.Format == "" || opts.Format == "table"
	format := opts.Format
	if isTable {
		format = "table"
	}
	// A value starting with "-" would be read by trivy as a flag.
	if dockerImage == "" || strings.HasPrefix(dockerImage, "-") {
		return fmt.Errorf("invalid image name %q", dockerImage)
	}

	args := []string{"image", dockerImage, "--format", format}
	if opts.IgnoreUnfixed {
		args = append(args, "--ignore-unfixed")
	}
	if opts.FailOn != "" {
		severities, err := severitiesFrom(opts.FailOn)
		if err != nil {
			return err
		}
		args = append(args, "--severity", severities, "--exit-code", fmt.Sprint(exitFindings), "--exit-on-eol", fmt.Sprint(exitEndOfLife))
	}

	cmd := utils.Command(context.Background(), "trivy", args...)
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	if isTable {
		pterm.Info.Println("Running 'trivy image' scan...")
	}
	err := cmd.Run()

	var verdict error
	var exit *exec.ExitError
	if opts.FailOn != "" && errors.As(err, &exit) {
		switch exit.ExitCode() {
		case exitFindings:
			verdict = fmt.Errorf("%s has security issues of severity %s or higher", dockerImage, strings.ToUpper(opts.FailOn))
		case exitEndOfLife:
			verdict = fmt.Errorf("%s uses an operating system that is end of life, so its vulnerabilities are no longer all known; move to a supported base image", dockerImage)
		}
	}
	if err != nil && verdict == nil {
		if isTable {
			pterm.Error.Println("Error running 'trivy image':", err)
			if errStr := stderrBuf.String(); errStr != "" {
				pterm.Error.Println(errStr)
			}
			ai.AIExplainError(useAI, err.Error())
		}
		return fmt.Errorf("failed to run 'trivy image': %w", err)
	}

	if !isTable {
		fmt.Println(stdoutBuf.String())
		return verdict
	}
	if out := stdoutBuf.String(); out != "" {
		pterm.Info.Println("Trivy scan results : ", out)
	}
	if verdict != nil {
		pterm.Error.Println(verdict)
		return verdict
	}
	pterm.Success.Println("Scan completed successfully.")
	return nil
}
