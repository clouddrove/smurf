package selm

import (
	"cmp"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/spf13/cobra"
)

var testTimeout int
var testOutputFormat string

// testCmd runs the tests that a chart brings against the deployed release.
var testCmd = &cobra.Command{
	Use:   "test [RELEASE]",
	Short: "Run the tests of a deployed release",
	Long: `Run the tests of a deployed release, as "helm test" does.
A test is an object in the chart with the annotation "helm.sh/hook: test", usually a pod that calls the application. Its log is printed, and the command fails when a test does.
Without an argument, the release is the one in smurf.yaml.`,
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(testOutputFormat); err != nil {
			return err
		}
		var release string
		if len(args) == 1 {
			release = args[0]
		} else {
			name, _, err := releaseAndChart(args)
			if err != nil {
				return err
			}
			release = name
		}
		run := func() (*helm.TestReport, error) {
			return helm.RunTests(release, cmp.Or(configs.Namespace, "default"), time.Duration(testTimeout)*time.Second, useAI)
		}
		if testOutputFormat == "json" {
			return result.Run("selm test", func() (any, error) { return run() })
		}
		_, err := run()
		return err
	},
	Example: `
# Check the application after a deploy
smurf selm test my-release -n prod

# Release and namespace from smurf.yaml
smurf selm test

# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
smurf selm test my-release -o json
`,
}

func init() {
	testCmd.Flags().StringVarP(&configs.Namespace, "namespace", "n", "", "Namespace of the release (default: the one in smurf.yaml, or \"default\")")
	testCmd.Flags().IntVar(&testTimeout, "timeout", 300, "Time in seconds to wait for each test")
	testCmd.Flags().StringVarP(&testOutputFormat, "output", "o", "table", "output format (table|json)")
	testCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	testCmd.ValidArgsFunction = completeReleaseNames
	_ = testCmd.RegisterFlagCompletionFunc("namespace", completeNamespaces)
	selmCmd.AddCommand(testCmd)
}
