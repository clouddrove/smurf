package cmd

import (
	"os"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"

	"github.com/clouddrove/smurf/internal/mcpserver"
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Let AI agents inspect Terraform, Helm and images through smurf (read-only)",
	Long: `Run a Model Context Protocol server on stdin and stdout.

An AI agent such as Claude Code, Cursor or Copilot starts this command itself and
can then plan Terraform, check drift, find out why a Helm release is failing, and
scan images. No tool changes infrastructure.

The server uses the kubeconfig context and cloud credentials of the environment
it is started in. Point it at the environment you want the agent to see.
Planning runs the providers and data sources in the configuration, so only use
it on Terraform code you trust.`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Stdout carries the protocol, so anything smurf prints goes to stderr.
		out := os.Stdout
		os.Stdout = os.Stderr
		pterm.SetDefaultOutput(os.Stderr)
		return mcpserver.Serve(cmd.Context(), version, os.Stdin, out)
	},
	Example: `
  # Claude Code
  claude mcp add smurf -- smurf mcp

  # Cursor, VS Code and other clients: add to the MCP configuration
  { "mcpServers": { "smurf": { "command": "smurf", "args": ["mcp"] } } }
`,
}

func init() {
	RootCmd.AddCommand(mcpCmd)
}
