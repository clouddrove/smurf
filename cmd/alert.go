package cmd

import (
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/notify"
	"github.com/clouddrove/smurf/internal/terraform"
)

// alerting are the commands that change something, and the search for drift.
var alerting = []string{
	"smurf deploy",
	"smurf selm install", "smurf selm upgrade", "smurf selm rollback", "smurf selm uninstall", "smurf selm provision",
	"smurf stf apply", "smurf stf destroy", "smurf stf provision", "smurf stf drift",
}

// alertOutcome tells Slack that a command failed, or with SMURF_SLACK_ON=always
// that it changed something.
func alertOutcome(c *cobra.Command, args []string, err error) {
	if !notify.Enabled() || !slices.Contains(alerting, c.CommandPath()) || errors.Is(err, terraform.ErrOperationCancelled) {
		return
	}
	if dry := c.Flags().Lookup("dry-run"); dry != nil && dry.Value.String() == "true" {
		return
	}
	switch {
	case err != nil:
		Alert(c, args, "❌", "failed", err.Error())
	case notify.Always() && c.Name() != "drift":
		Alert(c, args, "✅", "succeeded", "")
	}
}

// Alert sends one line about a command to Slack. A message that cannot be sent
// is a warning, and does not change the outcome of the command.
func Alert(c *cobra.Command, args []string, icon, outcome, detail string) {
	if !notify.Enabled() {
		return
	}
	title := []string{icon, c.CommandPath()}
	if len(args) > 0 {
		title = append(title, args[0]) // the release, or a plan file
	}
	for _, name := range []string{"namespace", "dir"} {
		if f := c.Flags().Lookup(name); f != nil && f.Changed {
			title = append(title, strings.Trim(f.Value.String(), "[]"))
		}
	}
	if env := configs.EnvironmentName(); env != "" {
		title = append(title, "("+env+")")
	}
	if err := notify.Slack(c.Context(), strings.Join(append(title, outcome), " "), detail); err != nil {
		pterm.Warning.WithWriter(os.Stderr).Printfln("The Slack message was not sent: %v", err)
	}
}
