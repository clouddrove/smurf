package helm

import (
	"cmp"
	"fmt"
	"time"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/pterm/pterm"
	"helm.sh/helm/v4/pkg/action"
)

// UninstallOptions contains configuration for the uninstall operation
type UninstallOptions struct {
	ReleaseName    string
	Namespace      string
	Timeout        time.Duration
	DisableHooks   bool
	IgnoreNotFound bool
	Cascade        string // "background", "foreground", or "orphan"
}

// HelmUninstall removes a release and the objects Helm installed for it. Objects
// that only carry the label of the release are left alone: they can belong to
// another tool, or be kept on purpose with "helm.sh/resource-policy: keep".
func HelmUninstall(opts UninstallOptions, useAI bool) error {
	actionConfig, err := newActionConfig(settings, opts.Namespace, false)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to initialize Helm: %w", err)
	}
	return uninstallRelease(actionConfig, opts, useAI)
}

func uninstallRelease(actionConfig *action.Configuration, opts UninstallOptions, useAI bool) error {
	client := action.NewUninstall(actionConfig)
	client.WaitStrategy = waitStrategy(true)
	client.Timeout = opts.Timeout
	client.DisableHooks = opts.DisableHooks
	client.IgnoreNotFound = opts.IgnoreNotFound
	client.Description = "smurf selm uninstall"
	client.DeletionPropagation = cmp.Or(opts.Cascade, "background")

	spinner, _ := pterm.DefaultSpinner.Start(fmt.Sprintf("Uninstalling release %s...", opts.ReleaseName))
	resp, err := client.Run(opts.ReleaseName)
	_ = spinner.Stop()
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to uninstall release %s from namespace %s: %w", opts.ReleaseName, opts.Namespace, err)
	}
	if resp == nil || resp.Release == nil {
		pterm.Info.Printfln("Release %s does not exist in namespace %s", opts.ReleaseName, opts.Namespace)
		return nil
	}
	if resp.Info != "" { // the objects that were kept
		pterm.Info.Println(resp.Info)
	}
	pterm.Success.Printfln("Successfully uninstalled release %s from namespace %s", opts.ReleaseName, opts.Namespace)
	return nil
}
