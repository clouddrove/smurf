package cmd

import (
	"context"
	"io"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/pterm/pterm"
	"github.com/pterm/pterm/putils"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var (
	version = "dev"     // will be overridden by ldflags during build
	commit  = "none"    // will be set by ldflags
	date    = "unknown" // will be set by ldflags
)

var originalHelpFunc func(*cobra.Command, []string)

// RootCmd represents the base command.
var RootCmd = &cobra.Command{
	Use:     "smurf",
	Version: version, // This enables --version flag automatically
	Short:   "Smurf is a tool for automating common commands across Terraform, Docker, and more",
	Long: `Smurf is a command-line interface built with Cobra, designed to simplify and automate commands for essential tools like Terraform and Docker. It provides intuitive, unified commands to execute Terraform plans, Docker container management, and other DevOps tasks seamlessly from one interface.
			If you are facing issues, unable to find a command, or need help, please create an issue at: https://github.com/clouddrove/smurf/issues`,
	Run: func(cmd *cobra.Command, args []string) {
		_ = cmd.Help()
	},
	Example: `smurf --help`,
}

func Execute() {
	// Subcommands register through their own init functions, so the tree is
	// only complete once here.
	wireAIExplain(RootCmd)

	RootCmd.SetErr(redErrors{os.Stderr})
	if os.Getenv("CI") != "" && os.Getenv("NO_COLOR") == "" {
		color.NoColor = false // the log of a CI system is no terminal, but shows colors
	}

	err := RootCmd.ExecuteContext(context.Background())
	if err != nil {
		os.Exit(1)
	}
}

// redErrors shows the first line of an error in red. Cobra writes an error at once.
type redErrors struct{ io.Writer }

func (w redErrors) Write(p []byte) (int, error) {
	if line, rest, _ := strings.Cut(string(p), "\n"); strings.HasPrefix(line, "Error:") {
		_, err := io.WriteString(w.Writer, pterm.Red(line)+"\n"+rest)
		return len(p), err
	}
	return w.Writer.Write(p)
}

func init() {
	// Set up custom help display
	originalHelpFunc = RootCmd.HelpFunc()
	RootCmd.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if term.IsTerminal(int(os.Stdout.Fd())) {
			displayBigText()
		}
		originalHelpFunc(cmd, args)
	})

	// Add commands
	RootCmd.AddCommand(versionCmd)
}

// display smurf word
func displayBigText() {
	pterm.DefaultBigText.WithLetters(
		putils.LettersFromStringWithStyle("S", pterm.FgCyan.ToStyle()),
		putils.LettersFromStringWithStyle("murf", pterm.FgLightMagenta.ToStyle()),
	).Render()
}
