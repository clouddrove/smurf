package stf

import (
	"os"

	cli "github.com/clouddrove/smurf/cmd"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var driftDirs []string
var driftParallel int
var driftVars []string
var driftVarFiles []string
var driftOutputFormat string
var driftDetailedExitCode bool

// driftCmd defines a subcommand that detects drift between state and infrastructure for Terraform.
var driftCmd = &cobra.Command{
	Use:          "drift",
	Short:        "Detect drift between state and infrastructure for Terraform",
	SilenceUsage: true,
	Args:         rejectExpandedGlob,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(driftOutputFormat); err != nil {
			return err
		}
		var drifted bool
		var err error
		opts := terraform.PlanOptions{Dir: driftDirs[0], Vars: driftVars, VarFiles: driftVarFiles}
		if terraform.SeveralDirs(driftDirs) {
			asText := driftOutputFormat != "json"
			run := func() (reports any, err error) {
				reports, drifted, err = terraform.DriftDirs(cmd.Context(), driftDirs, opts, driftParallel, asText, useAI)
				return reports, err
			}
			if asText {
				_, err = run()
			} else {
				err = result.Run("stf drift", run)
			}
		} else if driftOutputFormat == "json" {
			err = result.Run("stf drift", func() (any, error) {
				report, err := terraform.PlanChanges(cmd.Context(), opts)
				if err != nil {
					return nil, err
				}
				drifted = report.HasChanges
				terraform.PublishDrift(opts.Dir, report)
				return report, nil
			})
		} else {
			drifted, err = terraform.DetectDrift(cmd.Context(), opts, useAI)
		}
		if err != nil {
			return err
		}
		if drifted {
			cli.Alert(cmd, args, "⚠️", "found drift", "")
		}
		if driftDetailedExitCode && drifted {
			os.Exit(2)
		}
		return nil
	},
	Example: `
	smurf stf drift
	smurf stf drift --dir=/path/to/terraform

	# Several directories: repeat --dir, or quote a glob
	smurf stf drift --dir='infra/*'

	# In a scheduled job: exit 0 = no drift, 1 = error, 2 = drift
	smurf stf drift --dir='infra/*' --detailed-exitcode

	# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
	smurf stf drift -o json
	`,
}

func init() {
	driftCmd.Flags().StringArrayVar(&driftDirs, "dir", []string{"."}, "Specify the directory containing Terraform configuration (can be repeated, or a quoted glob such as 'infra/*')")
	driftCmd.Flags().IntVar(&driftParallel, "parallel", 4, "How many directories to check at the same time")
	driftCmd.Flags().StringArrayVar(&driftVars, "var", []string{}, "Specify a variable in 'NAME=VALUE' format")
	driftCmd.Flags().StringArrayVar(&driftVarFiles, "var-file", []string{}, "Specify a file containing variables")
	driftCmd.Flags().BoolVar(&driftDetailedExitCode, "detailed-exitcode", false, "Return exit code 2 when there is drift (0 = no drift, 1 = error)")
	addLockTimeout(driftCmd)
	driftCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	driftCmd.Flags().StringVarP(&driftOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = driftCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	stfCmd.AddCommand(driftCmd)
}
