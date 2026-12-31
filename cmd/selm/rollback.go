package selm

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// rollbackCmd facilitates rolling back a Helm release to a specified previous revision.
// It either takes both RELEASE and REVISION as command-line arguments or reads them
// from a config file if none are provided. The user can also configure namespace, timeout,
// debug, and force options. If the release or revision is invalid, an error is returned.
// rollbackTimeout backs rollback's --timeout flag. See installTimeout in
// install.go for why each command owns its own variable.
var rollbackTimeout int

var rollbackCmd = &cobra.Command{
	Use:   "rollback [RELEASE] [REVISION]",
	Short: "Roll back a release to a previous revision",
	Long: `Roll back a release to a previous revision.
The first argument is the name of the release to roll back, and the second is the revision number to roll back to.`,
	Example: `
      smurf selm rollback nginx 2
      smurf selm rollback nginx 2 --namespace mynamespace --debug
      smurf selm rollback nginx 2 --force --timeout 600
      smurf selm rollback
	  smurf selm rollback --history-max 5
      # In this example, it will read RELEASE and REVISION from the config file
    `,
	SilenceUsage: true,
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) != 0 && len(args) != 2 {
			pterm.Error.Printfln("requires either exactly two arguments (RELEASE and REVISION) or none")
			return errors.New("requires either exactly two arguments (RELEASE and REVISION) or none")
		}

		if len(args) == 2 {
			revision, err := strconv.Atoi(args[1])
			if err != nil {
				pterm.Error.Printfln("invalid revision number '%s': %v", args[1], err)
				return fmt.Errorf("invalid revision number '%s': %v", args[1], err)
			}
			if revision < 1 {
				pterm.Error.Printfln("revision must be a positive integer")
				return errors.New("revision must be a positive integer")
			}
		}

		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		var releaseName string
		var revision int

		if len(args) == 2 {
			releaseName = args[0]
			revision, _ = strconv.Atoi(args[1])
		} else {
			data, err := configs.LoadConfig(configs.FileName)
			if err != nil {
				return err
			}

			releaseName = data.Selm.ReleaseName
			if releaseName == "" {
				releaseName = filepath.Base(data.Selm.ChartName)
			}

			revision = data.Selm.Revision
			if revision < 1 {
				pterm.Error.Printfln("revision must be a positive integer")
				return errors.New("revision must be a positive integer")
			}

			if configs.Namespace == "" && data.Selm.Namespace != "" {
				configs.Namespace = data.Selm.Namespace
			}
		}

		if releaseName == "" || revision < 1 {
			pterm.Error.Printfln("RELEASE and REVISION must be provided either as arguments or in the config")
			return errors.New("RELEASE and REVISION must be provided either as arguments or in the config")
		}

		if configs.Namespace == "" {
			configs.Namespace = "default"
		}

		rollbackOpts := helm.RollbackOptions{
			Namespace: configs.Namespace,
			Debug:     configs.Debug,
			Force:     configs.Force,
			Timeout:   rollbackTimeout,
			Wait:      configs.Wait,
		}

		err := helm.HelmRollback(releaseName, revision, rollbackOpts, historyMax, useAI)
		if err != nil {
			return err
		}
		pterm.Success.Printfln("Successfully rolled back release '%v' to revision '%v'", releaseName, revision)
		return nil
	},
}

func init() {
	rollbackCmd.Flags().StringVarP(&configs.Namespace, "namespace", "n", "", "Namespace of the release (default: the one in smurf.yaml, or \"default\")")
	rollbackCmd.Flags().BoolVar(&configs.Debug, "debug", false, "Enable debug logging")
	rollbackCmd.Flags().BoolVar(&configs.Force, "force", false, "Force rollback even if there are conflicts")
	rollbackCmd.Flags().IntVar(&rollbackTimeout, "timeout", 300, "Timeout for the rollback operation in seconds")
	rollbackCmd.Flags().BoolVar(&configs.Wait, "wait", true, "Wait until all resources are rolled back successfully")
	rollbackCmd.Flags().IntVar(&historyMax, "history-max", 10, "Limit the maximum number of revisions saved per release")
	rollbackCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")

	rollbackCmd.ValidArgsFunction = completeReleaseNames
	_ = rollbackCmd.RegisterFlagCompletionFunc("namespace", completeNamespaces)

	selmCmd.AddCommand(rollbackCmd)
}
