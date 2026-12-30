package stf

import (
	"github.com/clouddrove/smurf/internal/result"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var driftDir string
var driftOutputFormat string

// driftCmd defines a subcommand that detects drift between state and infrastructure for Terraform.
var driftCmd = &cobra.Command{
	Use:          "drift",
	Short:        "Detect drift between state and infrastructure for Terraform",
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(driftOutputFormat); err != nil {
			return err
		}
		if driftOutputFormat == "json" {
			return result.Run("stf drift", func() (any, error) {
				report, err := terraform.PlanChanges(cmd.Context(), terraform.PlanOptions{Dir: driftDir})
				if err != nil {
					return nil, err
				}
				return report, nil
			})
		}
		return terraform.DetectDrift(driftDir, useAI)
	},
	Example: `
	smurf stf drift
	smurf stf drift --dir=/path/to/terraform

	# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
	smurf stf drift -o json
	`,
}

func init() {
	driftCmd.Flags().StringVar(&driftDir, "dir", ".", "Specify the directory containing Terraform configuration")
	driftCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	driftCmd.Flags().StringVarP(&driftOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = driftCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	stfCmd.AddCommand(driftCmd)
}
