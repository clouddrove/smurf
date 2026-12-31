package stf

import (
	"fmt"

	"github.com/clouddrove/smurf/cmd"
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

// stfCmd represents the 'stf' command
var stfCmd = &cobra.Command{
	Use:           "stf",
	Short:         "Subcommand for Terraform-related actions",
	Long:          `stf is a subcommand that groups various Terraform-related actions under a single command.`,
	SilenceErrors: true,
	// Without this, cobra treats an unknown subcommand as a positional
	// argument, runs the block below and exits 0. `smurf stf aply` would then
	// look like success to a pipeline that never ran anything.
	Args: cobra.NoArgs,
	PersistentPreRunE: func(c *cobra.Command, args []string) error {
		return cmd.Report(c, applyConfig(c, args))
	},
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("Use 'smurf stf [command]' to run Terraform-related actions")
	},
	Example: `smurf stf --help`,
}

func addLockTimeout(c *cobra.Command) {
	c.Flags().DurationVar(&terraform.LockTimeout, "lock-timeout", 0, "How long to wait for a state lock that another run holds, such as 5m (default: do not wait)")
}

func init() {
	cmd.RootCmd.AddCommand(stfCmd)
}
