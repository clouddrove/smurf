package selm

import (
	"context"
	"fmt"
	"os"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/ci"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/clouddrove/smurf/internal/result"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	diffOutputFormat     string
	diffDetailedExitCode bool
	diffComment          bool
)

var diffCmd = &cobra.Command{
	Use:   "diff [RELEASE] [CHART]",
	Short: "Show what an upgrade would change, without changing it",
	Long: `Compare the deployed release with what "smurf selm upgrade" would send to the
cluster. Nothing is changed. Pass the same values flags as for the upgrade.

A release that does not exist shows every object as added. The values of a Secret
are never shown, only that a key was added, changed or removed.

The comparison is with the manifest Helm stored, so a change somebody made with
kubectl does not appear. Helm hooks and the crds directory of a chart are left out.`,
	Args:         cobra.MaximumNArgs(2),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := result.ValidateFormat(diffOutputFormat); err != nil {
			return err
		}
		var report *helm.DiffReport
		diff := func() (err error) {
			report, err = compareRelease(cmd.Context(), args)
			return err
		}

		if diffOutputFormat == "json" {
			if err := result.Run("selm diff", func() (any, error) {
				if err := diff(); err != nil {
					return nil, err
				}
				return report, nil
			}); err != nil {
				return err
			}
		} else {
			if err := diff(); err != nil {
				return err
			}
			helm.PrintDiff(report)
		}
		if diffDetailedExitCode && report.HasChanges {
			os.Exit(2)
		}
		return nil
	},
	Example: `
			# See what an upgrade would change
			smurf selm diff my-release ./mychart -n prod -f values-prod.yaml

			# Release, chart and namespace from smurf.yaml
			smurf selm diff

			# CI/CD: exit 0 = no changes, 1 = error, 2 = changes pending
			smurf selm diff my-release ./mychart --detailed-exitcode

			# Show the changes in the pull request
			smurf selm diff my-release ./mychart --comment

			# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
			smurf selm diff my-release ./mychart -o json
	`,
}

// compareRelease compares the release with the chart, and adds the result to the
// CI summary. It changes nothing in the cluster.
func compareRelease(ctx context.Context, args []string) (*helm.DiffReport, error) {
	releaseName, chartPath, err := releaseAndChart(args)
	if err != nil {
		return nil, err
	}
	report, err := helm.DiffRelease(ctx, helm.DiffOptions{
		Release: releaseName, Chart: chartPath, Namespace: configs.Namespace,
		ValuesFiles: configs.File, Set: configs.Set, SetLiteral: configs.SetLiteral,
		RepoURL: RepoURL, Version: Version, Kustomize: helm.Kustomize, UpdateCRDs: helm.UpdateCRDs,
	})
	if err != nil {
		return nil, err
	}
	if diffComment {
		ci.CommentAs(fmt.Sprintf("selm diff %s %s", report.Namespace, report.Release))
	}
	helm.PublishDiffSummary(report)
	return report, nil
}

// dryRun is "--dry-run" of install and upgrade.
func dryRun(ctx context.Context, args []string) error {
	report, err := compareRelease(ctx, args)
	if err != nil {
		return err
	}
	helm.PrintDiff(report)
	pterm.Info.Println("Dry run: nothing was changed.")
	return nil
}

func init() {
	diffCmd.Flags().StringSliceVar(&configs.Set, "set", []string{}, "Set values on the command line (can specify multiple or separate values with commas: key1=val1,key2=val2)")
	diffCmd.Flags().StringSliceVar(&configs.SetLiteral, "set-literal", []string{}, "Set literal values on the command line (values are always treated as strings)")
	diffCmd.Flags().StringSliceVarP(&configs.File, "values", "f", []string{}, "Specify values in a YAML file (can specify multiple)")
	diffCmd.Flags().StringVarP(&configs.Namespace, "namespace", "n", "", "Namespace of the release (default: the one in smurf.yaml, or \"default\")")
	diffCmd.Flags().StringVar(&RepoURL, "repo-url", "", "Helm repository URL")
	diffCmd.Flags().StringVar(&Version, "version", "", "Helm chart version")
	diffCmd.Flags().BoolVar(&diffDetailedExitCode, "detailed-exitcode", false, "Return exit code 2 when changes are pending (0 = no changes, 1 = error)")
	diffCmd.Flags().BoolVar(&diffComment, "comment", false, "Write the changes as a comment to the pull or merge request, and update it on the next run (GitHub Actions and GitLab CI)")
	diffCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	diffCmd.Flags().StringVarP(&diffOutputFormat, "output", "o", "table", "output format (table|json)")
	_ = diffCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json"}, cobra.ShellCompDirectiveDefault
	})

	diffCmd.ValidArgsFunction = completeReleaseNames
	_ = diffCmd.RegisterFlagCompletionFunc("namespace", completeNamespaces)

	addKustomize(diffCmd)
	addUpdateCRDs(diffCmd)
	selmCmd.AddCommand(diffCmd)
}
