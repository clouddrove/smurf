package selm

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	createNamespace     bool
	installIfNotPresent bool
	wait                bool
	historyMax          int
	useAI               bool
	forceUpgrade        bool
)

// upgradeCmd facilitates upgrading an existing Helm release or installing it if it's not present
// upgradeTimeout backs upgrade's --timeout flag. See installTimeout in
// install.go for why each command owns its own variable.
var upgradeTimeout int

// skipVerify backs --skip-verify.
var skipVerify bool

// upgradeOutputFormat backs --output.
var upgradeOutputFormat string

var upgradeCmd = &cobra.Command{
	Use:          "upgrade [NAME] [CHART]",
	Short:        "Upgrade a deployed Helm chart.",
	Args:         cobra.MaximumNArgs(2),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(upgradeOutputFormat); err != nil {
			return err
		}
		if upgradeOutputFormat == "json" {
			return result.Run("selm upgrade", func() (any, error) {
				releaseName, err := runUpgrade(args)
				return helm.NewReleaseReport(configs.Namespace, releaseName), err
			})
		}
		_, err := runUpgrade(args)
		return err
	},
	Example: `
			# Upgrade without waiting (default behavior)
			smurf selm upgrade my-release ./mychart

			# Upgrade and wait for resources to be ready
			smurf selm upgrade my-release ./mychart --wait

			# Upgrade with custom timeout and waiting
			smurf selm upgrade my-release ./mychart --timeout 600 --wait

			# Install if not present without waiting (default)
			smurf selm upgrade my-release ./mychart --install

			# Install if not present with waiting
			smurf selm upgrade my-release ./mychart --install --wait

			# Upgrade with limited history
			smurf selm upgrade my-release ./mychart --history-max 5

			# Upgrade with all options
			smurf selm upgrade my-release ./mychart --wait --timeout 300 --history-max 3 --atomic

			# Force upgrade (Helm native behavior - forces delete/recreate)
			smurf selm upgrade my-release ./mychart --force

			# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
			smurf selm upgrade my-release ./mychart --install -o json
	`,
}

// runUpgrade upgrades, or with --install installs, a release and returns the
// name it resolved, which can come from an argument or from smurf.yaml.
func runUpgrade(args []string) (releaseName string, err error) {
	var chartPath string

	// An upgrade can fail before helm.HelmUpgrade is ever entered, most
	// commonly on the release-exists check against an unreachable cluster.
	// Reporting from here covers those too; helm.ReportFailureToCI only
	// publishes the first failure, so this does not duplicate the report
	// the upgrade itself makes.
	defer func() {
		if err != nil {
			helm.ReportFailureToCI(configs.Namespace, releaseName, "Helm upgrade", err)
		}
	}()

	if configs.Debug {
		pterm.EnableDebugMessages()
		pterm.Println("=== DEBUG MODE ENABLED ===")
	}

	releaseName, chartPath, err = releaseAndChart(args)
	if err != nil {
		return releaseName, err
	}

	timeoutDuration := time.Duration(upgradeTimeout) * time.Second

	if configs.Debug {
		pterm.Printf("Configuration\n")
		pterm.Printf("  - Release: %s\n", releaseName)
		pterm.Printf("  - Chart: %s\n", chartPath)
		pterm.Printf("  - Namespace: %s\n", configs.Namespace)
		pterm.Printf("  - Timeout: %v\n", timeoutDuration)
		pterm.Printf("  - Atomic: %t\n", configs.Atomic)
		pterm.Printf("  - Create Namespace: %t\n", createNamespace)
		pterm.Printf("  - Install if not present: %t\n", installIfNotPresent)
		pterm.Printf("  - Wait: %t\n", wait)
		pterm.Printf("  - Force: %t (Helm native flag)\n", forceUpgrade)
		pterm.Printf("  - Set values: %v\n", configs.Set)
		pterm.Printf("  - Values files: %v\n", configs.File)
		pterm.Printf("  - Set literal: %v\n", configs.SetLiteral)
		pterm.Printf("  - Repo URL: %s\n", RepoURL)
		pterm.Printf("  - Version: %s\n", Version)
		pterm.Printf("  - History Max: %d\n", historyMax)
	}

	// Check if release exists
	exists, err := helm.HelmReleaseExists(releaseName, configs.Namespace, configs.Debug, useAI)
	if err != nil {
		return releaseName, err
	}

	if !exists {
		if installIfNotPresent {
			if configs.Debug {
				pterm.Println("Release not found, installing...")
			}
			if err := helm.HelmInstall(releaseName, chartPath, configs.Namespace, configs.File, timeoutDuration, configs.Atomic, configs.Debug, configs.Set, configs.SetLiteral, RepoURL, Version, wait, useAI); err != nil {
				return releaseName, err
			}
			if configs.Debug {
				pterm.Println("Installation completed successfully")
			}
			return releaseName, nil
		} else {
			return releaseName, fmt.Errorf("release %s not found in namespace %s. Use --install flag to install it", releaseName, configs.Namespace)
		}
	}

	if configs.Debug {
		pterm.Println("Release exists, proceeding with upgrade")
	}

	if configs.Namespace == "" {
		configs.Namespace = "default"
		if configs.Debug {
			pterm.Printf("Using default namespace: %s\n", configs.Namespace)
		}
	}

	if configs.Debug {
		pterm.Println("Starting Helm upgrade...")
	}

	err = helm.HelmUpgrade(
		releaseName,
		chartPath,
		configs.Namespace,
		configs.Set,
		configs.File,
		configs.SetLiteral,
		createNamespace,
		configs.Atomic,
		timeoutDuration,
		configs.Debug,
		RepoURL,
		Version,
		wait,
		historyMax,
		useAI,
		forceUpgrade,
		skipVerify,
	)
	if err != nil {
		return releaseName, err
	}

	return releaseName, nil
}

// releaseAndChart takes the release and chart from the arguments, and whatever
// is missing from smurf.yaml. It then also fills in the namespace.
func releaseAndChart(args []string) (releaseName, chartPath string, err error) {
	if len(args) >= 1 {
		releaseName = args[0]
		if configs.Debug {
			pterm.Printf("Release name from argument: %s\n", releaseName)
		}
	}
	if len(args) >= 2 {
		chartPath = args[1]
		if configs.Debug {
			pterm.Printf("Chart path from argument: %s\n", chartPath)
		}
	}

	if releaseName == "" || chartPath == "" {
		if configs.Debug {
			pterm.Println("Loading configuration from file...")
		}
		data, err := configs.LoadConfig(configs.FileName)
		if err != nil {
			return releaseName, chartPath, err
		}

		if releaseName == "" {
			releaseName = data.Selm.ReleaseName
			if releaseName == "" {
				releaseName = filepath.Base(data.Selm.ChartName)
			}
			if configs.Debug {
				pterm.Printf("Using release name from config: %s\n", releaseName)
			}
		}
		if chartPath == "" {
			chartPath = data.Selm.ChartName
			if configs.Debug {
				pterm.Printf("Using chart path from config: %s\n", chartPath)
			}
		}

		if releaseName == "" || chartPath == "" {
			return releaseName, chartPath, errors.New("RELEASE and CHART must be provided either as arguments or in the config")
		}

		if configs.Namespace == "default" && data.Selm.Namespace != "" {
			configs.Namespace = data.Selm.Namespace
			if configs.Debug {
				pterm.Printf("Using namespace from config: %s\n", configs.Namespace)
			}
		}
	}

	if releaseName == "" || chartPath == "" {
		pterm.Error.Printfln("RELEASE and CHART must be provided")
		return releaseName, chartPath, errors.New("RELEASE and CHART must be provided")
	}

	return releaseName, chartPath, nil
}

func init() {
	upgradeCmd.Flags().StringSliceVar(&configs.Set, "set", []string{}, "Set values on the command line (can specify multiple or separate values with commas: key1=val1,key2=val2)")
	upgradeCmd.Flags().StringSliceVar(&configs.SetLiteral, "set-literal", []string{}, "Set literal values on the command line (values are always treated as strings)")
	upgradeCmd.Flags().StringSliceVarP(&configs.File, "values", "f", []string{}, "Specify values in a YAML file (can specify multiple)")
	upgradeCmd.Flags().StringVarP(&configs.Namespace, "namespace", "n", "default", "Specify the namespace to install the release into")
	upgradeCmd.Flags().BoolVar(&createNamespace, "create-namespace", false, "Create the namespace if it does not exist")
	upgradeCmd.Flags().BoolVar(&configs.Atomic, "atomic", false, "If set, the installation process purges the chart on fail, the upgrade process rolls back changes, and the upgrade process waits for the resources to be ready")
	upgradeCmd.Flags().IntVar(&upgradeTimeout, "timeout", 120, "Time to wait for any individual Kubernetes operation (like Jobs for hooks)")
	upgradeCmd.Flags().BoolVar(&configs.Debug, "debug", false, "Enable verbose output")
	upgradeCmd.Flags().BoolVar(&installIfNotPresent, "install", false, "Install the chart if it is not already installed")
	upgradeCmd.Flags().BoolVar(&forceUpgrade, "force", false, "Force resource updates through delete/recreate if needed")
	upgradeCmd.Flags().StringVar(&RepoURL, "repo-url", "", "Helm repository URL")
	upgradeCmd.Flags().StringVar(&Version, "version", "", "Helm chart version")
	// Readiness is verified by default. This is the way out for a deliberate
	// fire-and-forget rollout, rather than making everyone opt in to knowing
	// whether their deploy worked.
	upgradeCmd.Flags().BoolVar(&skipVerify, "skip-verify", false, "Do not wait for resources to become ready; report success as soon as Helm returns")
	upgradeCmd.Flags().BoolVar(&wait, "wait", false, "Wait until all Pods, PVCs, Services, and minimum number of Pods of a Deployment are ready before marking success")
	upgradeCmd.Flags().IntVar(&historyMax, "history-max", 10, "Limit the maximum number of revisions saved per release")
	upgradeCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")

	upgradeCmd.Flags().StringVarP(&upgradeOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = upgradeCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	upgradeCmd.ValidArgsFunction = completeReleaseNames
	_ = upgradeCmd.RegisterFlagCompletionFunc("namespace", completeNamespaces)

	selmCmd.AddCommand(upgradeCmd)
}
