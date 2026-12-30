package stf

import (
	"github.com/clouddrove/smurf/internal/result"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var driftDirs []string
var driftParallel int
var driftVars []string
var driftVarFiles []string
var driftOutputFormat string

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
		opts := terraform.PlanOptions{Dir: driftDirs[0], Vars: driftVars, VarFiles: driftVarFiles}
		if terraform.SeveralDirs(driftDirs) {
			asText := driftOutputFormat != "json"
			run := func() (any, error) {
				return terraform.DriftDirs(cmd.Context(), driftDirs, opts, driftParallel, asText, useAI)
			}
			if asText {
				_, err := run()
				return err
			}
			return result.Run("stf drift", run)
		}
		if driftOutputFormat == "json" {
			return result.Run("stf drift", func() (any, error) {
				report, err := terraform.PlanChanges(cmd.Context(), opts)
				if err != nil {
					return nil, err
				}
				return report, nil
			})
		}
		return terraform.DetectDrift(opts, useAI)
	},
	Example: `
	smurf stf drift
	smurf stf drift --dir=/path/to/terraform

	# Several directories: repeat --dir, or quote a glob
	smurf stf drift --dir='infra/*'

	# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
	smurf stf drift -o json
	`,
}

func init() {
	driftCmd.Flags().StringArrayVar(&driftDirs, "dir", []string{"."}, "Specify the directory containing Terraform configuration (can be repeated, or a quoted glob such as 'infra/*')")
	driftCmd.Flags().IntVar(&driftParallel, "parallel", 4, "How many directories to check at the same time")
	driftCmd.Flags().StringArrayVar(&driftVars, "var", []string{}, "Specify a variable in 'NAME=VALUE' format")
	driftCmd.Flags().StringArrayVar(&driftVarFiles, "var-file", []string{}, "Specify a file containing variables")
	driftCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	driftCmd.Flags().StringVarP(&driftOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = driftCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	stfCmd.AddCommand(driftCmd)
}
