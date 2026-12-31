package helm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/clouddrove/smurf/internal/utils"
	"github.com/pterm/pterm"
)

// HelmPluginInstall installs one or more Helm plugins. With
// verify, Helm 4 refuses sources without a signature, such as Git repositories.
func HelmPluginInstall(plugins string, verify bool) error {
	var failed []error
	pluginList := strings.Split(plugins, ",")
	for _, plugin := range pluginList {
		plugin = strings.TrimSpace(plugin)
		if plugin == "" {
			pterm.Warning.Printfln("Helm plugin empty")
			continue
		}

		pterm.Info.Printfln("Installing Helm plugin: %s\n", plugin)
		args := []string{"plugin", "install", plugin}
		if !verify { // Helm 3 does not know the flag
			args = append(args, "--verify=false")
		}
		cmd := utils.Command(context.Background(), "helm", args...)
		installOutput, err := cmd.CombinedOutput()
		if err != nil && strings.Contains(string(installOutput), "already exists") {
			pterm.Warning.Printfln("Helm plugin already installed: %s\n", plugin)
			continue
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w: %s", plugin, err, strings.TrimSpace(string(installOutput))))
			continue
		}
		pterm.Success.Printfln("Helm plugin installed successfully: %s\n", plugin)
	}
	return errors.Join(failed...)
}
