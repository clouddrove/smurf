package selm

import (
	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/spf13/cobra"
)

// provisionCmd is a subcommand that orchestrates a more comprehensive Helm workflow
// by combining multiple steps like lint, and install or upgrade.
// It supports configurable arguments or fallback to values specified in the config file,
// as well as an optional custom namespace.
var provisionCmd = &cobra.Command{
	Use:          "provision [RELEASE] [CHART]",
	Short:        "Lint a chart, then install or upgrade the release",
	Args:         cobra.MaximumNArgs(2),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		releaseName, chartPath, err := releaseAndChart(args)
		if err != nil {
			return err
		}
		return helm.HelmProvision(releaseName, chartPath, configs.Namespace, configs.File, useAI)
	},
	Example: `
smurf selm provision my-release ./mychart
smurf selm provision
# In this example, it will read RELEASE and CHART from the config file
smurf selm provision my-release ./mychart -n custom-namespace -f values-prod.yaml
`,
}

func init() {
	provisionCmd.Flags().StringVarP(&configs.Namespace, "namespace", "n", "", "Specify the namespace to provision the Helm chart")
	provisionCmd.Flags().StringSliceVarP(&configs.File, "values", "f", []string{}, "Specify values in a YAML file (can specify multiple)")
	provisionCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")

	_ = provisionCmd.RegisterFlagCompletionFunc("namespace", completeNamespaces)

	selmCmd.AddCommand(provisionCmd)
}
