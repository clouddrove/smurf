package stf

import (
	"github.com/clouddrove/smurf/internal/terraform"
	"github.com/spf13/cobra"
)

var graphDir string

// graphCmd defines a subcommand that generates a visual representation of the Terraform resources.
var graphCmd = &cobra.Command{
	Use:          "graph",
	Short:        "Generate a visual graph of Terraform resources",
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return terraform.Graph(graphDir, useAI)
	},
	Example: `
	smurf stf graph --dir <terraform-directory>
	smurf stf graph
	smurf stf graph | dot -Tpng -o graph.png
	`,
}

func init() {
	graphCmd.Flags().StringVar(&graphDir, "dir", ".", "Specify the directory containing Terraform configurations")
	graphCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	stfCmd.AddCommand(graphCmd)
}
