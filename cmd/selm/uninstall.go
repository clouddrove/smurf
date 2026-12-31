package selm

import (
	"errors"
	"path/filepath"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var uninstallCmd = &cobra.Command{
	Use:   "uninstall [NAME]",
	Short: "Uninstall a Helm release and all its resources",
	Long: `Uninstall a Helm release with the Kubernetes objects it installed. Objects with the
annotation "helm.sh/resource-policy: keep" stay in the cluster. A release that does
not exist is an error, unless you pass --ignore-not-found.`,
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		var releaseName string

		if len(args) >= 1 {
			releaseName = args[0]
		}

		if releaseName == "" {
			data, err := configs.LoadConfig(configs.FileName)
			if err != nil {
				return err
			}

			releaseName = data.Selm.ReleaseName
			if releaseName == "" {
				releaseName = filepath.Base(data.Selm.ChartName)
			}

			if releaseName == "" {
				pterm.Error.Printfln("NAME must be provided either as an argument or in the config")
				return errors.New("NAME must be provided either as an argument or in the config")
			}

			if configs.Namespace == "" && data.Selm.Namespace != "" {
				configs.Namespace = data.Selm.Namespace
			}
		}

		if configs.Namespace == "" {
			configs.Namespace = "default"
		}

		// Get flags
		timeout, _ := cmd.Flags().GetDuration("timeout")
		disableHooks, _ := cmd.Flags().GetBool("no-hooks")
		ignoreNotFound, _ := cmd.Flags().GetBool("ignore-not-found")
		cascade, _ := cmd.Flags().GetString("cascade")

		// Configure uninstall options
		opts := helm.UninstallOptions{
			ReleaseName:    releaseName,
			Namespace:      configs.Namespace,
			Timeout:        timeout,
			DisableHooks:   disableHooks,
			IgnoreNotFound: ignoreNotFound,
			Cascade:        cascade,
		}

		err := helm.HelmUninstall(opts, useAI)
		if err != nil {
			return err
		}
		return nil
	},
	Example: `
smurf selm uninstall my-release
# Uninstalls 'my-release' from the 'default' namespace

smurf selm uninstall my-release -n my-namespace
# Uninstalls 'my-release' from the 'my-namespace' namespace

smurf selm uninstall
# Reads NAME from the config file and uninstalls from the specified namespace or 'default' if not set
`,
}

func init() {
	uninstallCmd.Flags().StringVarP(&configs.Namespace, "namespace", "n", "", "Namespace of the release")
	uninstallCmd.Flags().Duration("timeout", 10*time.Minute, "Time to wait for deletion")
	uninstallCmd.Flags().Bool("no-hooks", false, "Prevent hooks from running during uninstall")
	uninstallCmd.Flags().Bool("ignore-not-found", false, "Succeed when the release does not exist")
	uninstallCmd.Flags().String("cascade", "background", "Delete cascading policy (background, foreground, orphan)")
	uninstallCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")

	uninstallCmd.ValidArgsFunction = completeReleaseNames
	_ = uninstallCmd.RegisterFlagCompletionFunc("namespace", completeNamespaces)

	selmCmd.AddCommand(uninstallCmd)
}
