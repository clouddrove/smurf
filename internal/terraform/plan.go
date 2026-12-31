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

	planOptions := []tfexec.PlanOption{}

	// Handle state file
	if state != "" {
		Info("Using custom state file: %s", state)
		planOptions = append(planOptions, tfexec.State(state)) //nolint:staticcheck // behind the --state flag, which people still use
	}

	// Handle output plan file
	if out != "" {
		// Terraform writes relative to the directory it runs in.
		path := out
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, out)
		}
		outDir := filepath.Dir(path)
		if outDir != "" && outDir != "." {
			if _, err := os.Stat(outDir); os.IsNotExist(err) {
				Error("Output directory does not exist: %s", outDir)
				return false, fmt.Errorf("output directory does not exist: %s", outDir)
			}
		}

		// Check if we can write to the file
		if _, err := os.Stat(path); err == nil {
			Warn("Plan file %s already exists and will be overwritten", out)
		}

		Info("Saving execution plan to: %s", out)
		planOptions = append(planOptions, tfexec.Out(out))
	}

	// Apply variables
	if len(vars) > 0 {
		Info("Setting %d variable(s)...", len(vars))
		for _, v := range vars {
			Info("Using variable: %s", variableName(v))
			planOptions = append(planOptions, tfexec.Var(v))
		}
	}

	// Apply variable files with validation
	if len(varFiles) > 0 {
		Info("Loading %d variable file(s)...", len(varFiles))
		files, err := resolveVarFiles(dir, varFiles)
		if err != nil {
			ai.AIExplainError(useAI, err.Error())
			return false, err
		}
		for _, vf := range files {
			Info("Using var-file: %s", vf)
			planOptions = append(planOptions, tfexec.VarFile(vf))
		}
	}

	// Handle targets
	if len(targets) > 0 {
		Info("Targeting %d resource(s)...", len(targets))
		for _, target := range targets {
			Info("Using target: %s", target)
			planOptions = append(planOptions, tfexec.Target(target))
		}
	}

	// Destroy flag support
	if destroy {
		Warn("Planning for destruction of infrastructure resources...")
		planOptions = append(planOptions, tfexec.Destroy(true))
	}

	// Refresh flag support
	if !refresh {
		Info("Skipping state refresh...")
		planOptions = append(planOptions, tfexec.Refresh(false))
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
		// What ShowPlanFile copies to stdout is JSON, with values in it.
		tf.SetStdout(io.Discard)
		if out == "" {
			text, err := tf.ShowPlanFileRaw(context.Background(), planFile)
			if err != nil {
				return false, fmt.Errorf("failed to read plan: %w", err)
			}
			_, _ = customWriter.Write([]byte(text))
		}
		plan, err := tf.ShowPlanFile(context.Background(), planFile)
		if err != nil {
			return false, fmt.Errorf("failed to read plan: %w", err)
		}
		PublishPlan(dir, newPlanReport(plan, hasChanges))
	}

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

	return hasChanges, nil
}
