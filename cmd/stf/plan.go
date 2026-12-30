package stf

import (
	"os"

	"github.com/clouddrove/smurf/internal/result"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var planVarNameValue []string
var planVarFile []string
var planDir string
var planDestroy bool
var planTarget []string
var planRefresh bool
var planState string
var planOut string
var planDetailedExitCode bool
var planOutputFormat string

// planCmd defines a subcommand that generates and shows an execution plan for Terraform
var planCmd = &cobra.Command{
	Use:          "plan",
	Short:        "Generate and show an execution plan for Terraform",
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(planOutputFormat); err != nil {
			return err
		}

		var hasChanges bool
		var err error
		if planOutputFormat == "json" {
			err = result.Run("stf plan", func() (any, error) {
				report, err := terraform.PlanChanges(cmd.Context(), terraform.PlanOptions{
					Vars: planVarNameValue, VarFiles: planVarFile, Targets: planTarget,
					Dir: planDir, State: planState, Out: planOut,
					Destroy: planDestroy, NoRefresh: !planRefresh,
				})
				if err != nil {
					return nil, err
				}
				hasChanges = report.HasChanges
				terraform.PublishPlanSummary(planDir, report)
				return report, nil
			})
		} else {
			hasChanges, err = terraform.Plan(planVarNameValue, planVarFile, planDir, planDestroy, planTarget, planRefresh, planState, planOut, useAI)
		}
		if err != nil {
			return err
		}
		if planDetailedExitCode && hasChanges {
			os.Exit(2)
		}
		return nil
	},
	Example: `
    smurf stf plan

    # Specify variables
    smurf stf plan --var="region=us-west-2"

    # Specify multiple variables
    smurf stf plan --var="region=us-west-2" --var="instance_type=t2.micro"

    # Specify a custom directory
    smurf stf plan --dir=/path/to/terraform/files

    # Plan for destroy
    smurf stf plan --destroy

    # Target specific resources
    smurf stf plan --target=aws_instance.web
    smurf stf plan --target=module.vpc
    smurf stf plan --target=aws_instance.web --target=aws_security_group.web

    # Skip refresh
    smurf stf plan --refresh=false

    # Use custom state file
    smurf stf plan --state=/path/to/terraform.tfstate
    smurf stf plan --state=prod.tfstate

    # Combine with other flags
    smurf stf plan --target=aws_instance.web --destroy --var="instance_type=t2.micro" --refresh=false --state=prod.tfstate
    smurf stf plan --out=prod.plan --var-file=vars.tfvars

    # CI/CD: exit 0 = no changes, 1 = error, 2 = changes pending
    smurf stf plan --detailed-exitcode --out=tfplan --var-file=vars.tfvars

    # One JSON document on stdout, for scripts and AI agents (logs go to stderr)
    smurf stf plan -o json
    `,
}

func init() {
	planCmd.Flags().StringArrayVar(&planVarNameValue, "var", []string{}, "Specify a variable in 'NAME=VALUE' format")
	planCmd.Flags().StringArrayVar(&planVarFile, "var-file", []string{}, "Specify a file containing variables")
	planCmd.Flags().StringVar(&planDir, "dir", ".", "Specify the directory containing Terraform files")
	planCmd.Flags().BoolVar(&planDestroy, "destroy", false, "Generate a destroy plan")
	planCmd.Flags().StringArrayVar(&planTarget, "target", []string{}, "Target specific resources, modules, or resources in modules")
	planCmd.Flags().BoolVar(&planRefresh, "refresh", true, "Update state prior to checking for differences")
	planCmd.Flags().StringVar(&planState, "state", "", "Path to read and save the Terraform state")
	planCmd.Flags().StringVar(&planOut, "out", "", "Path to save the generated execution plan")
	planCmd.Flags().BoolVar(&planDetailedExitCode, "detailed-exitcode", false, "Return exit code 2 when changes are pending (0 = no changes, 1 = error)")
	planCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	planCmd.Flags().StringVarP(&planOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = planCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	stfCmd.AddCommand(planCmd)
}
