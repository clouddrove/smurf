package stf

import (
	"errors"
	"os"

	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var applyVarNameValue []string
var applyVarFile []string
var applyLock bool
var applyDirs []string
var applyAutoApprove bool
var applyTarget []string
var applyState string
var applyPlanFile string
var useAI bool

// applyCmd defines a subcommand that applies the changes required to reach the desired state of Terraform Infrastructure.
var applyCmd = &cobra.Command{
	Use:          "apply [plan-file]",
	Short:        "Apply the changes required to reach the desired state of Terraform Infrastructure",
	SilenceUsage: true,
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) == 1 {
			if info, err := os.Stat(args[0]); err != nil || !info.IsDir() {
				return nil // a plan file
			}
		}
		return rejectExpandedGlob(cmd, args)
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		// If a plan file is provided, we skip the approval prompt entirely
		// and auto-approve is ignored
		planFile := applyPlanFile

		if len(args) > 0 && applyPlanFile == "" {
			planFile = args[0]
		}

		// If we have a plan file (either from flag or positional arg), use ApplyWithPlan

		if terraform.SeveralDirs(applyDirs) && applyState != "" {
			return errors.New("--state belongs to one directory, and cannot be used with several")
		}
		if terraform.SeveralDirs(applyDirs) && planFile != "" {
			if err := terraform.CheckSavedPlans(applyDirs, planFile); err != nil {
				return err
			}
			return eachDir(applyDirs, false, func(dir string) error {
				saved, err := terraform.SavedPlan(dir, planFile)
				if err != nil || saved == "" {
					return err
				}
				return terraform.ApplyWithPlan(saved, applyVarNameValue, applyVarFile, applyLock, dir, applyTarget, "", useAI)
			})
		}
		if planFile != "" {
			return terraform.ApplyWithPlan(planFile, applyVarNameValue, applyVarFile, applyLock, applyDirs[0], applyTarget, applyState, useAI)
		}

		// No plan file provided - use the regular apply flow with auto-approve option
		return eachDir(applyDirs, false, func(dir string) error {
			return terraform.Apply(applyAutoApprove, applyVarNameValue, applyVarFile, applyLock, dir, applyTarget, applyState, useAI)
		})
	},
	Example: `
	# Apply command
	smurf stf apply

	# Specify variables
	smurf stf apply --var="region=us-west-2"

	# Skip approval prompt
	smurf stf apply --auto-approve

	# Apply using a plan file (automatically skips confirmation)
	smurf stf apply plan.out

	# Apply using a plan file with variables
	smurf stf apply plan.out --var="region=us-west-2"

	# Specify multiple variables
	smurf stf apply --var="region=us-west-2" --var="instance_type=t2.micro"

	# Specify a custom directory
	smurf stf apply --dir=/path/to/terraform/files

	# Several directories, in the order of stf.dependsOn in smurf.yaml
	smurf stf apply --dir='infra/*'

	# Exactly the plans that were reviewed: each directory holds its own
	smurf stf plan --dir='infra/*' --out=tfplan
	smurf stf apply --dir='infra/*' --plan=tfplan

	# Target specific resources
	smurf stf apply --target=aws_instance.web
	smurf stf apply --target=module.vpc
	smurf stf apply --target=aws_instance.web --target=aws_security_group.web

	# Use custom state file
	smurf stf apply --state=/path/to/terraform.tfstate
	smurf stf apply --state=prod.tfstate
	`,
}

func init() {
	applyCmd.Flags().StringArrayVar(&applyVarNameValue, "var", []string{}, "Specify a variable in 'NAME=VALUE' format")
	applyCmd.Flags().StringArrayVar(&applyVarFile, "var-file", []string{}, "Specify a file containing variables")
	applyCmd.Flags().BoolVar(&applyAutoApprove, "auto-approve", false, "Skip interactive approval of plan before applying")
	applyCmd.Flags().BoolVar(&applyLock, "lock", true, "Hold a state lock during the operation (disable with --lock=false)")
	applyCmd.Flags().StringArrayVar(&applyDirs, "dir", []string{"."}, "Specify the directory containing Terraform files (can be repeated, or a quoted glob such as 'infra/*')")
	applyCmd.Flags().StringArrayVar(&applyTarget, "target", []string{}, "Target specific resources, modules, or resources in modules")
	applyCmd.Flags().StringVar(&applyState, "state", "", "Path to read and save the Terraform state")
	applyCmd.Flags().StringVar(&applyPlanFile, "plan", "", "Plan file to apply, without asking. With several directories, its name inside each of them")
	addLockTimeout(applyCmd)
	applyCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	stfCmd.AddCommand(applyCmd)
}
