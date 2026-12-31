package selm

import (
	"errors"
	"fmt"
	"strings"

	"github.com/clouddrove/smurf/internal/helm"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var pluginVerify bool

// pluginInstallCmd is a subcommand that installs multiple Helm plugins.
var pluginInstallCmd = &cobra.Command{
	Use:          "install [PLUGINS]",
	Short:        "Install one or more Helm plugins (comma-separated).",
	Args:         cobra.MinimumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		pluginNames := strings.Join(args, ",")
		if pluginNames == "" {
			pterm.Error.Printfln("At least one PLUGIN name must be provided")
			return errors.New("at least one PLUGIN name must be provided")
		}

		pterm.Info.Println(fmt.Sprintf("Installing Helm plugins: %s", pluginNames))
		err := helm.HelmPluginInstall(pluginNames, pluginVerify)
		if err != nil {
			pterm.Error.Printfln("Helm plugin install failed: %v", err)
			return fmt.Errorf("helm plugin install failed: %w", err)
		}
		pterm.Success.Println("Helm plugins installed successfully.")
		return nil
	},
	Example: `
  smurf selm plugin install ./my-plugin
  # Helm 4 cannot check the signature of a plugin in a Git repository
  smurf selm plugin install https://github.com/databus23/helm-diff --verify=false
  `,
}

func init() {
	pluginInstallCmd.Flags().BoolVar(&pluginVerify, "verify", true, "Check the signature of the plugin (Helm 4). Needs to be off for plugins in a Git repository")
	pluginCmd.AddCommand(pluginInstallCmd)
}
