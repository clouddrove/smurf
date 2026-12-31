package sdkr

import (
	"fmt"

	"github.com/spf13/cobra"
)

// pushCmd represents the push subcommand for sdkr command to push images to Docker Hub, ACR, GCR, ECR
var pushCmd = &cobra.Command{
	Use:   "push",
	Short: "Push cmd helps to push images to Docker Hub, ACR, GCR, ECR",
	// See sdkrCmd: without this an unknown target exits 0 and pushes nothing.
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("Use 'smurf sdkr push [command]' to push images to Docker Hub, ACR, GCR, ECR ")
		return nil
	},
	Example: `smurf sdkr push --help`,
}

func init() {

	sdkrCmd.AddCommand(pushCmd)
}
