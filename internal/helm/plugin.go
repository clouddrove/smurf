package helm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/clouddrove/smurf/internal/utils"
	"github.com/pterm/pterm"
)

// HelmPluginInstall installs one or more Helm plugins
func HelmPluginInstall(plugins string) error {
	var failed []error
	pluginList := strings.Split(plugins, ",")
	for _, plugin := range pluginList {
		plugin = strings.TrimSpace(plugin)
		if plugin == "" {
			pterm.Warning.Printfln("Helm plugin empty")
			continue
		}

		// Check if plugin is already installed
		checkCmd := utils.Command(context.Background(), "helm", "plugin", "list")
		output, err := checkCmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("failed to list the installed Helm plugins: %w: %s", err, strings.TrimSpace(string(output)))
		}

		if strings.Contains(string(output), plugin) {
			pterm.Warning.Printfln("Helm plugin already installed: %s\n", plugin)
			continue
		}

		// Install plugin if not found
		pterm.Info.Printfln("Installing Helm plugin: %s\n", plugin)
		cmd := utils.Command(context.Background(), "helm", "plugin", "install", plugin)
		installOutput, err := cmd.CombinedOutput()
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w: %s", plugin, err, strings.TrimSpace(string(installOutput))))
			continue
		}
		pterm.Success.Printfln("Helm plugin installed successfully: %s\n", plugin)
	}
	return errors.Join(failed...)
}
