package terraform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/hashicorp/terraform-exec/tfexec"
	tfjson "github.com/hashicorp/terraform-json"
)

// ErrOperationCancelled is returned when a user declines an interactive
// approval prompt. Returning it (instead of nil) lets the error propagate to
// RootCmd.Execute, so the CLI exits non-zero and scripts or CI can tell that
// the operation was not carried out.
var ErrOperationCancelled = errors.New("operation cancelled by user")

// confirmApproval reports whether an operation may proceed. It returns nil when
// approved (either pre-approved via --auto-approve or the user typed "yes"), and
// ErrOperationCancelled when the user declined. ask is only invoked when the
// operation was not pre-approved.
func confirmApproval(approve bool, ask func() bool) error {
	if approve || ask() {
		return nil
	}
	return ErrOperationCancelled
}

func Apply(approve bool, vars []string,
	varFiles []string, lock bool,
	dir string, targets []string,
	state string, useAI bool) error {

	Step("Initializing Terraform client...")
	tf, err := initTerraform(dir, useAI)
	if err != nil {
		Error("Failed to initialize Terraform client: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	planFile, removePlan, err := privatePlanFile()
	if err != nil {
		return err
	}
	defer removePlan()

	planOptions, err := buildPlanOptions(dir, vars, varFiles, targets, state)
	if err != nil {
		Error("Failed to build plan: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	// Generate Plan
	Step("Generating Terraform plan...")
	hasChanges, err := tf.Plan(context.Background(), append(planOptions, tfexec.Out(planFile), tfexec.Lock(lock))...)
	if err != nil {
		Error("Failed to generate plan.")
		ai.AIExplainError(useAI, err.Error())
		return tidyError(err)
	}
	Success("Terraform plan generated successfully.")

	// Show Plan
	show, err := showPlan(tf, planFile, useAI)
	if err != nil {
		return err
	}

	if !hasChanges {
		Warn("No changes to apply. Everything is up to date.")
		return nil
	}

	// Approval
	showTarget(dir)
	if err := confirmApproval(approve, askForApproval); err != nil {
		Warn("Operation cancelled by user.")
		return err
	}

	// Apply
	Step("Applying changes...")
	tf.SetStdout(os.Stdout)

	applyOpts := buildApplyOptions(lock, planFile, state, targets)

	err = tf.Apply(context.Background(), applyOpts...)
	if err != nil {
		Error("Terraform apply failed.")
		ai.AIExplainError(useAI, err.Error())
		return tidyError(err)
	}

	Success("Terraform changes applied successfully.")
	summarizeChanges(show)

	return nil
}

func ApplyWithPlan(planFile string, vars []string,
	varFiles []string, lock bool,
	dir string, targets []string,
	state string, useAI bool) error {

	Step("Initializing Terraform client...")
	tf, err := initTerraform(dir, useAI)
	if err != nil {
		return err
	}

	planFile, err = resolveFile("plan file", dir, planFile)
	if err != nil {
		return err
	}

	Info("Applying plan from file: %s", planFile)

	show, err := showPlan(tf, planFile, useAI)
	if err != nil {
		return err
	}

	if report := newPlanReport(show, true); len(report.Changes)+len(report.OutputChanges) == 0 {
		Warn("No changes to apply. Everything is up to date.")
		return nil
	}

	showTarget(dir)
	Step("Applying changes from plan file...")
	tf.SetStdout(os.Stdout)

	applyOpts := buildApplyOptions(lock, planFile, state, targets)

	applyOpts, err = addVarsAndFiles(dir, vars, varFiles, applyOpts)
	if err != nil {
		return err
	}

	err = tf.Apply(context.Background(), applyOpts...)
	if err != nil {
		Error("Terraform apply failed.")
		ai.AIExplainError(useAI, err.Error())
		return tidyError(err)
	}

	Success("Terraform changes applied successfully.")
	summarizeChanges(show)

	return nil
}

///////////////////////
// 🔧 Helper Functions
///////////////////////

func initTerraform(dir string, useAI bool) (*tfexec.Terraform, error) {
	tf, err := GetTerraform(dir)
	if err != nil {
		Error("Failed to initialize Terraform client: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return nil, err
	}
	return tf, nil
}

// LockTimeout is how long to wait for a state lock that someone else holds.
var LockTimeout time.Duration

func lockTimeout() *tfexec.LockTimeoutOption { return tfexec.LockTimeout(LockTimeout.String()) }

func buildPlanOptions(dir string, vars []string, varFiles []string, targets []string, state string) ([]tfexec.PlanOption, error) {
	opts := []tfexec.PlanOption{lockTimeout()}

	if state != "" {
		opts = append(opts, tfexec.State(state)) //nolint:staticcheck // behind the --state flag, which people still use
	}

	for _, v := range vars {
		opts = append(opts, tfexec.Var(v))
	}

	files, err := resolveVarFiles(dir, varFiles)
	if err != nil {
		return nil, err
	}
	for _, vf := range files {
		opts = append(opts, tfexec.VarFile(vf))
	}

	for _, t := range targets {
		opts = append(opts, tfexec.Target(t))
	}

	return opts, nil
}

func buildApplyOptions(lock bool, planOrDir string, state string, targets []string) []tfexec.ApplyOption {
	opts := []tfexec.ApplyOption{
		tfexec.Lock(lock),
		lockTimeout(),
		tfexec.DirOrPlan(planOrDir),
	}

	if state != "" {
		opts = append(opts, tfexec.State(state)) //nolint:staticcheck // behind the --state flag, which people still use
	}

	for _, t := range targets {
		opts = append(opts, tfexec.Target(t))
	}

	return opts
}

func addVarsAndFiles(dir string, vars []string, varFiles []string, opts []tfexec.ApplyOption) ([]tfexec.ApplyOption, error) {
	files, err := resolveVarFiles(dir, varFiles)
	if err != nil {
		return nil, err
	}
	for _, vf := range files {
		opts = append(opts, tfexec.VarFile(vf))
	}

	for _, v := range vars {
		opts = append(opts, tfexec.Var(v))
	}

	return opts, nil
}

func showPlan(tf *tfexec.Terraform, planFile string, useAI bool) (*tfjson.Plan, error) {
	Step("Showing plan details...")

	planDetail, err := tf.ShowPlanFileRaw(context.Background(), planFile)
	if err != nil {
		Error("Failed to read plan: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return nil, err
	}

	var buffer bytes.Buffer
	writer := &CustomColorWriter{
		Buffer: &buffer,
		Writer: os.Stdout,
	}

	_, _ = writer.Write([]byte(colorizeNoChanges(string(planDetail))))

	show, err := tf.ShowPlanFile(context.Background(), planFile)
	if err != nil {
		Error("Failed to parse plan: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return nil, err
	}

	return show, nil
}

func summarizeChanges(show *tfjson.Plan) {
	added, changed, destroyed := 0, 0, 0

	for _, resource := range show.ResourceChanges {
		for _, action := range resource.Change.Actions {
			switch action {
			case tfjson.ActionCreate:
				added++
			case tfjson.ActionUpdate:
				changed++
			case tfjson.ActionDelete:
				destroyed++
			}
		}
	}

	Success("Apply complete! Resources: %d added, %d changed, %d destroyed", added, changed, destroyed)
}

func askForApproval() bool {
	var input string
	fmt.Print("\nDo you want to perform these actions? Only 'yes' will be accepted to approve.\nEnter a value: ")
	_, _ = fmt.Scanln(&input) // no answer is a no
	fmt.Println()
	return input == "yes"
}

func colorizeNoChanges(plan string) string {
	lines := strings.Split(plan, "\n")

	for i, line := range lines {
		if strings.Contains(line, "No changes.") ||
			strings.Contains(line, "Your infrastructure matches the configuration") ||
			strings.Contains(line, "no differences") ||
			strings.Contains(line, "no changes are needed") {
			lines[i] = fmt.Sprintf("\033[32m%s\033[0m", line)
		}
	}

	return strings.Join(lines, "\n")
}
