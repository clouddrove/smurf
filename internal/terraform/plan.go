package terraform

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/clouddrove/smurf/internal/ci"
	"github.com/hashicorp/terraform-exec/tfexec"
)

// Plan runs 'terraform plan' and outputs the plan to the console.
// It allows setting variables either via command-line arguments or variable files.
// The function provides user feedback through spinners and colored messages,
// and handles any errors that occur during the planning process.
func Plan(vars []string, varFiles []string,
	dir string, destroy bool,
	targets []string, refresh bool,
	state string, out string,
	useAI bool) (bool, error) {

	Step("Initializing Terraform client...")
	tf, err := GetTerraform(dir)
	if err != nil {
		Error("Failed to initialize Terraform client: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return false, err
	}

	var outputBuffer bytes.Buffer
	customWriter := &CustomColorWriter{
		Buffer: &outputBuffer,
		Writer: os.Stdout,
	}

	tf.SetStdout(customWriter)

	// Start planning process
	Info("Starting infrastructure planning in directory: %s", dir)

	if err := checkPlanTarget(dir, out); err != nil {
		return false, err
	}
	describePlan(vars, varFiles, targets, state, destroy, refresh)
	planOptions, err := buildPlanOptions(dir, vars, varFiles, targets, state)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return false, err
	}
	planOptions = append(planOptions, tfexec.Destroy(destroy), tfexec.Refresh(refresh))
	if out != "" {
		planOptions = append(planOptions, tfexec.Out(out))
	}

	// Execute Terraform plan and get the hasChanges boolean
	Step("Generating Terraform plan...")
	planFile := out
	summarize := ci.SummaryEnabled() || ci.OutputEnabled()
	if summarize && out == "" {
		// The summary and the step outputs are read from a plan file. Terraform would advise applying
		// that file, which is gone in a moment, so the plan is printed from it.
		private, remove, err := privatePlanFile()
		if err != nil {
			return false, err
		}
		defer remove()
		planFile = private
		planOptions = append(planOptions, tfexec.Out(planFile))
		tf.SetStdout(io.Discard)
	}
	hasChanges, err := tf.Plan(context.Background(), planOptions...)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return false, tidyError(err)
	}
	if summarize {
		if err := publishPlanFile(tf, dir, planFile, out == "", hasChanges, customWriter); err != nil {
			return false, err
		}
	}

	announcePlan(dir, out, hasChanges)
	return hasChanges, nil
}

func announcePlan(dir, out string, hasChanges bool) {
	if out != "" {
		Success("Terraform plan saved to: %s", out)
		hint := out
		if dir != "" {
			hint += " --dir " + dir
		}
		Info("To apply exactly this plan, run: smurf stf apply %s", hint)
	} else if !hasChanges {
		Success("No changes; the infrastructure is up to date with the current configuration.")
	} else {
		Success("Terraform plan executed successfully. Review the changes above before applying.")
	}
}

// checkPlanTarget says early that a plan cannot be saved. Terraform writes it
// relative to the directory it runs in.
func checkPlanTarget(dir, out string) error {
	if out == "" {
		return nil
	}
	path := out
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, out)
	}
	outDir := filepath.Dir(path)
	if _, err := os.Stat(outDir); os.IsNotExist(err) {
		Error("Output directory does not exist: %s", outDir)
		return fmt.Errorf("output directory does not exist: %s", outDir)
	}
	if _, err := os.Stat(path); err == nil {
		Warn("Plan file %s already exists and will be overwritten", out)
	}
	Info("Saving execution plan to: %s", out)
	return nil
}

// describePlan says what the plan is made with. Of a variable only the name.
func describePlan(vars, varFiles, targets []string, state string, destroy, refresh bool) {
	if state != "" {
		Info("Using custom state file: %s", state)
	}
	for _, v := range vars {
		Info("Using variable: %s", variableName(v))
	}
	for _, vf := range varFiles {
		Info("Using var-file: %s", vf)
	}
	for _, target := range targets {
		Info("Using target: %s", target)
	}
	if destroy {
		Warn("Planning for destruction of infrastructure resources...")
	}
	if !refresh {
		Info("Skipping state refresh...")
	}
}

// publishPlanFile writes the job summary and the step outputs from a plan file.
// With show it also prints the plan, which has not been on the screen yet.
func publishPlanFile(tf *tfexec.Terraform, dir, planFile string, show, hasChanges bool, screen io.Writer) error {
	// What ShowPlanFile copies to stdout is JSON, with values in it.
	tf.SetStdout(io.Discard)
	if show {
		text, err := tf.ShowPlanFileRaw(context.Background(), planFile)
		if err != nil {
			return fmt.Errorf("failed to read plan: %w", err)
		}
		_, _ = screen.Write([]byte(text))
	}
	plan, err := tf.ShowPlanFile(context.Background(), planFile)
	if err != nil {
		return fmt.Errorf("failed to read plan: %w", err)
	}
	PublishPlan(dir, newPlanReport(plan, hasChanges))
	return nil
}
