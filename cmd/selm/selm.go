package selm

import (
	"strconv"

	"github.com/clouddrove/smurf/cmd"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// selmCmd represents the 'selm' subcommand command
var selmCmd = &cobra.Command{
	Use:   "selm",
	Short: "Subcommand for Helm-related actions",
	Long:  `selm is a subcommand that groups various Helm-related actions under a single command.`,
	// Without this, cobra treats an unknown subcommand as a positional
	// argument, runs the block below and exits 0. `smurf selm aply` would then
	// look like success to a pipeline that never ran anything.
	Args: cobra.NoArgs,
	PersistentPreRunE: func(c *cobra.Command, args []string) error {
		cfg, err := cmd.CheckEnvironment(c)
		if err != nil || cfg == nil {
			return cmd.Report(c, err)
		}
		// Commands given a release and chart do not read smurf.yaml. With an
		// environment chosen they would act on the namespace "default", without
		// the values of that environment.
		for flag, values := range map[string][]string{
			"namespace":   {cfg.Selm.Namespace},
			"kustomize":   {cfg.Selm.Kustomize},
			"update-crds": {strconv.FormatBool(cfg.Selm.UpdateCRDs)},
			"values":      append([]string{cfg.Selm.FileName}, cfg.Selm.ValuesFiles...),
		} {
			f := c.Flags().Lookup(flag)
			if f == nil || c == createChartCmd || f.Changed {
				continue
			}
			for _, value := range values {
				if value == "" {
					continue
				}
				if err := f.Value.Set(value); err != nil {
					return cmd.Report(c, err)
				}
			}
		}
		return nil
	},
	Run: func(cmd *cobra.Command, args []string) {
		pterm.FgBlue.Printfln("Use 'smurf selm [command]' to run Helm-related actions")
	},
	Example: `smurf selm --help`,
}

func addKustomize(c *cobra.Command) {
	c.Flags().StringVar(&helm.Kustomize, "kustomize", "", "Directory of a Kustomize component that changes what the chart renders")
}

func addUpdateCRDs(c *cobra.Command) {
	c.Flags().BoolVar(&helm.UpdateCRDs, "update-crds", false, "Also create and update the CRDs in the crds directory of the chart, which the whole cluster shares")
}

func init() {
	cmd.RootCmd.AddCommand(selmCmd)
}
