package stf

import (
	"errors"
	"fmt"
	"os"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/ci"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var planVarNameValue []string
var planVarFile []string
var planDirs []string
var planParallel int
var planChangedSince string
var planDestroy bool
var planTarget []string
var planRefresh bool
var planState string
var planOut string
var planDetailedExitCode bool
var planOutputFormat string
var planComment bool

// planCmd defines a subcommand that generates and shows an execution plan for Terraform
var planCmd = &cobra.Command{
	Use:          "plan",
	Short:        "Generate and show an execution plan for Terraform",
	SilenceUsage: true,
	Args:         rejectExpandedGlob,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(planOutputFormat); err != nil {
			return err
		}
		onlyChanged := cmd.Flags().Changed("changed-since")
		if onlyChanged && planChangedSince == "" {
			return errors.New("--changed-since is empty: name a branch, tag or commit")
		}

		if planComment {
			ci.CommentAs(fmt.Sprintf("stf plan %s %v destroy=%t", configs.EnvironmentName(), planDirs, planDestroy))
		}

		var hasChanges bool
		var err error
		opts := terraform.PlanOptions{
			Vars: planVarNameValue, VarFiles: planVarFile, Targets: planTarget,
			Dir: planDirs[0], State: planState, Out: planOut,
			Destroy: planDestroy, NoRefresh: !planRefresh, ChangedSince: planChangedSince,
		}
		if onlyChanged || terraform.SeveralDirs(planDirs) {
			asText := planOutputFormat != "json"
			run := func() (reports any, err error) {
				reports, hasChanges, err = terraform.PlanDirs(cmd.Context(), planDirs, opts, planParallel, asText, useAI)
				return reports, err
			}
			if asText {
				_, err = run()
			} else {
				err = result.Run("stf plan", run)
			}
		} else if planOutputFormat == "json" {
			err = result.Run("stf plan", func() (any, error) {
				report, err := terraform.PlanChanges(cmd.Context(), opts)
				if err != nil {
					return nil, err
				}
				hasChanges = report.HasChanges
				terraform.PublishPlan(opts.Dir, report)
				return report, nil
			})
		} else {
			hasChanges, err = terraform.Plan(planVarNameValue, planVarFile, opts.Dir, planDestroy, planTarget, planRefresh, planState, planOut, useAI)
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

    # Several directories: repeat --dir, or quote a glob
    smurf stf plan --dir='infra/*'
    smurf stf plan --dir=network --dir=database --parallel=2

    # Only the directories that a pull request changes, also through a local module
    smurf stf plan --dir='infra/*' --changed-since=origin/main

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

    # Show the changes in the pull request
    smurf stf plan --comment

    # One JSON document on stdout, for scripts and AI agents (logs go to stderr)
    smurf stf plan -o json
    `,
}

func init() {
	planCmd.Flags().StringArrayVar(&planVarNameValue, "var", []string{}, "Specify a variable in 'NAME=VALUE' format")
	planCmd.Flags().StringArrayVar(&planVarFile, "var-file", []string{}, "Specify a file containing variables")
	planCmd.Flags().StringArrayVar(&planDirs, "dir", []string{"."}, "Specify the directory containing Terraform files (can be repeated, or a quoted glob such as 'infra/*')")
	planCmd.Flags().IntVar(&planParallel, "parallel", 4, "How many directories to plan at the same time")
	planCmd.Flags().StringVar(&planChangedSince, "changed-since", "", "Skip directories where nothing changed since this Git branch, tag or commit, also not in the local modules and files they use")
	planCmd.Flags().BoolVar(&planDestroy, "destroy", false, "Generate a destroy plan")
	planCmd.Flags().StringArrayVar(&planTarget, "target", []string{}, "Target specific resources, modules, or resources in modules")
	planCmd.Flags().BoolVar(&planRefresh, "refresh", true, "Update state prior to checking for differences")
	planCmd.Flags().StringVar(&planState, "state", "", "Path to read and save the Terraform state")
	planCmd.Flags().StringVar(&planOut, "out", "", "File to save the plan in. With several directories, its name inside each of them")
	planCmd.Flags().BoolVar(&planDetailedExitCode, "detailed-exitcode", false, "Return exit code 2 when changes are pending (0 = no changes, 1 = error)")
	planCmd.Flags().BoolVar(&planComment, "comment", false, "Write the changes as a comment to the pull or merge request, and update it on the next run (GitHub Actions and GitLab CI)")
	addLockTimeout(planCmd)
	planCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	planCmd.Flags().StringVarP(&planOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = planCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	stfCmd.AddCommand(planCmd)
}
