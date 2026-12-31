package cmd

import (
	"context"
	"fmt"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/ci"
	"github.com/clouddrove/smurf/internal/helm"
	"github.com/pterm/pterm"
)

// previewDeploy is "deploy --dry-run". It checks what it can without building,
// and compares the release with what the deploy would install.
func previewDeploy(ctx context.Context) (*deployReport, error) {
	report := &deployReport{DryRun: true}
	cfg, err := configs.LoadConfig(configs.FileName)
	if err != nil {
		return report, err
	}

	var image []string
	if registries := enabledRegistries(cfg.Sdkr); len(registries) > 0 {
		repo, tag, err := configs.ParseImage(cfg.Sdkr.ImageName)
		if err != nil {
			return report, err
		}
		if _, err := BuildOptions(); err != nil {
			return report, err
		}
		report.Image = repo + ":" + tag
		image = []string{"image.repository=" + repo, "image.tag=" + tag} // what deploy writes into the values file
		pterm.Info.Printfln("Would build and push %s (%s)", report.Image, registries[0])
	}

	if cfg.Selm.HelmDeploy {
		if report.Changes, err = previewRelease(ctx, cfg, image); err != nil {
			return report, err
		}
		helm.PrintDiff(report.Changes)
	}
	pterm.Info.Println("Dry run: nothing was changed.")
	return report, nil
}

func previewRelease(ctx context.Context, cfg *configs.Config, image []string) (*helm.DiffReport, error) {
	release, namespace := helmTarget(cfg)
	values, err := getValuesFilePath(cfg.Selm, cfg.Selm.ChartName)
	if err != nil {
		return nil, err
	}
	changes, err := helm.DiffRelease(ctx, helm.DiffOptions{
		Release: release, Chart: cfg.Selm.ChartName, Namespace: namespace,
		ValuesFiles: helmValuesFiles(cfg.Selm.ChartName, values), SetLiteral: image,
	})
	if err != nil {
		return nil, err
	}
	if deployComment {
		ci.CommentAs(fmt.Sprintf("deploy %s %s", namespace, release))
	}
	helm.PublishDiffSummary(changes)
	return changes, nil
}
