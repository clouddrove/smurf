package selm

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	cli "github.com/clouddrove/smurf/cmd"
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

// upgradeDryRun backs --dry-run.
var upgradeDryRun bool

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
		if upgradeDryRun {
			if err := requireRelease(args); err != nil {
				return cli.Report(cmd, err)
			}
			if upgradeOutputFormat == "json" {
				return result.Run("selm upgrade", func() (any, error) {
					return compareRelease(cmd.Context(), args)
				})
			}
			return dryRun(cmd.Context(), args)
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

			# Show what would change, and change nothing
			smurf selm upgrade my-release ./mychart --dry-run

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

// requireRelease fails as the upgrade would when there is nothing to upgrade.
func requireRelease(args []string) error {
	releaseName, _, err := releaseAndChart(args)
	if err != nil || installIfNotPresent {
		return err
	}
	exists, err := helm.HelmReleaseExists(releaseName, configs.Namespace, configs.Debug)
	if err == nil && !exists {
		err = releaseNotFound(releaseName)
	}
	return err
}

func releaseNotFound(releaseName string) error {
	return fmt.Errorf("release %s not found in namespace %s. Use --install flag to install it", releaseName, configs.Namespace)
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

	exists, err := helm.HelmReleaseExists(releaseName, configs.Namespace, configs.Debug)
	if err != nil {
		return releaseName, err
	}
	if !exists {
		if !installIfNotPresent {
			return releaseName, releaseNotFound(releaseName)
		}
		return releaseName, helm.HelmInstall(releaseName, chartPath, configs.Namespace, configs.File, timeoutDuration, configs.Atomic, configs.Debug, configs.Set, configs.SetLiteral, RepoURL, Version, wait, useAI)
	}
	return releaseName, helm.HelmUpgrade(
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
}

// releaseAndChart takes the release and chart from the arguments, and whatever
// is missing from smurf.yaml. It then also fills in the namespace.
func releaseAndChart(args []string) (releaseName, chartPath string, err error) {
	defer func() { configs.Namespace = cmp.Or(configs.Namespace, "default") }()
	if len(args) >= 1 {
		releaseName = args[0]
	}
	if len(args) >= 2 {
		chartPath = args[1]
	}
	if releaseName != "" && chartPath != "" {
		return releaseName, chartPath, nil
	}

	data, err := configs.LoadConfig(configs.FileName)
	if err != nil {
		return releaseName, chartPath, err
	}
	chartPath = cmp.Or(chartPath, data.Selm.ChartName)
	if chartPath == "" {
		return releaseName, chartPath, errors.New("RELEASE and CHART must be provided either as arguments or in the config")
	}
	releaseName = cmp.Or(releaseName, data.Selm.ReleaseName, filepath.Base(chartPath))
	configs.Namespace = cmp.Or(configs.Namespace, data.Selm.Namespace)
	return releaseName, chartPath, nil
}

func init() {
	upgradeCmd.Flags().StringSliceVar(&configs.Set, "set", []string{}, "Set values on the command line (can specify multiple or separate values with commas: key1=val1,key2=val2)")
	upgradeCmd.Flags().StringSliceVar(&configs.SetLiteral, "set-literal", []string{}, "Set literal values on the command line (values are always treated as strings)")
	upgradeCmd.Flags().StringSliceVarP(&configs.File, "values", "f", []string{}, "Specify values in a YAML file (can specify multiple)")
	upgradeCmd.Flags().StringVarP(&configs.Namespace, "namespace", "n", "", "Namespace of the release (default: the one in smurf.yaml, or \"default\")")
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
	upgradeCmd.Flags().BoolVar(&upgradeDryRun, "dry-run", false, "Show what would change, and change nothing (as \"smurf selm diff\")")
	upgradeCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")

	upgradeCmd.Flags().StringVarP(&upgradeOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = upgradeCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	upgradeCmd.ValidArgsFunction = completeReleaseNames
	_ = upgradeCmd.RegisterFlagCompletionFunc("namespace", completeNamespaces)

	addKustomize(upgradeCmd)
	addUpdateCRDs(upgradeCmd)
	selmCmd.AddCommand(upgradeCmd)
}
