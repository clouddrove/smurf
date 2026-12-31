package terraform

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/hashicorp/terraform-exec/tfexec"
)

// Destroy executes 'destroy' to remove all managed infrastructure.
func Destroy(approve bool, lock bool,
	dir string, vars []string,
	varFiles []string,
	useAI bool) error {
	tf, err := GetTerraform(dir)
	if err != nil {
		Error("Failed to initialize Terraform client: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	Info("Preparing Terraform destroy operation in directory: %s", dir)

	planFile, removePlan, err := privatePlanFile()
	if err != nil {
		return err
	}
	defer removePlan()

	// Build plan options
	planOptions := []tfexec.PlanOption{
		tfexec.Destroy(true),
		tfexec.Out(planFile),
		tfexec.Lock(lock),
	}

	if len(vars) > 0 {
		Info("Setting %d variable(s)...", len(vars))
		for _, v := range vars {
			Info("Using variable: %s", variableName(v))
			planOptions = append(planOptions, tfexec.Var(v))
		}
	}

	if len(varFiles) > 0 {
		Info("Loading %d variable file(s)...", len(varFiles))
		files, err := resolveVarFiles(dir, varFiles)
		if err != nil {
			ai.AIExplainError(useAI, err.Error())
			return err
		}
		for _, vf := range files {
			Info("Using var-file: %s", vf)
			planOptions = append(planOptions, tfexec.VarFile(vf))
		}
	}

	// Generate destroy plan
	hasChanges, err := tf.Plan(context.Background(), planOptions...)
	if err != nil {
		Error("Failed to generate destroy plan.")
		ai.AIExplainError(useAI, err.Error())
		return tidyError(err)
	}

	show, err := tf.ShowPlanFile(context.Background(), planFile)
	if err != nil {
		Error("Failed to parse plan: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	if !hasChanges {
		Warn("No resources to destroy.")
		return nil
	}

	planDetail, err := tf.ShowPlanFileRaw(context.Background(), planFile)
	if err != nil {
		Error("Failed to show plan details: %v", err)
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	var outputBuffer bytes.Buffer
	customWriter := &CustomColorWriter{
		Buffer: &outputBuffer,
		Writer: os.Stdout,
	}
	customWriter.Write([]byte(planDetail))

	// Ask for confirmation if not auto-approved
	showTarget(dir)
	ask := func() bool {
		var confirmation string
		fmt.Print("\nDo you want to destroy these resources? Only 'yes' will be accepted to approve.\nEnter a value: ")
		fmt.Scanln(&confirmation)
		fmt.Println()
		return confirmation == "yes"
	}
	if err := confirmApproval(approve, ask); err != nil {
		Warn("Destroy operation aborted by user.")
		return err
	}

	tf.SetStdout(os.Stdout)

	// Build apply options for destroy
	applyOptions := []tfexec.ApplyOption{
		tfexec.Destroy(true),
		tfexec.DirOrPlan(planFile),
		tfexec.Lock(lock),
	}

	err = tf.Apply(context.Background(), applyOptions...)
	if err != nil {
		Error("Terraform destroy failed.")
		ai.AIExplainError(useAI, err.Error())
		return tidyError(err)
	}

	destroyed := 0
	for _, rc := range show.ResourceChanges {
		for _, action := range rc.Change.Actions {
			if strings.ToUpper(string(action)) == "DELETE" {
				destroyed++
			}
		}
	}

	Success("Destroy complete! Resources destroyed: %d", destroyed)
	return nil
}

// DestroyLogger remains the same...
type DestroyLogger struct {
	CustomColorWriter
	isDestroy bool
}

func (l *DestroyLogger) Write(p []byte) (n int, err error) {
	msg := string(p)

	if l.isDestroy {
		switch {
		case strings.Contains(msg, "Destroying..."):
			Warn("Destroying: %s", strings.TrimSpace(msg))
		case strings.Contains(msg, "Destruction complete"):
			Success("Destruction complete: %s", strings.TrimSpace(msg))
		case strings.Contains(msg, "Error:"):
			Error("%s", strings.TrimSpace(msg))
		default:
			fmt.Print(msg)
		}
		return len(p), nil
	}

	return l.CustomColorWriter.Writer.Write(p)
}
