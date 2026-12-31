package sdkr

import (
	"errors"
	"fmt"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/docker"
	"github.com/clouddrove/smurf/internal/utils"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

var (
	scanOutputFormat  string
	scanFailOn        string
	scanIgnoreUnfixed bool
)

// scanCmd provides functionality to scan a Docker image for known security issues.
// It supports both direct command-line arguments and configuration file values for the image name,
// and can fail when the image has issues of a given severity.
var scanCmd = &cobra.Command{
	Use:          "scan [IMAGE_NAME[:TAG]]",
	Short:        "Scan a Docker image for known vulnerabilities.",
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if !utils.ValidOutputFormat(scanOutputFormat, "table", "json", "sarif") {
			return fmt.Errorf("invalid output format %q: must be one of table, json, sarif", scanOutputFormat)
		}
		// Usually an unset variable in CI. Going on would skip the check.
		if cmd.Flags().Changed("fail-on") && scanFailOn == "" {
			return errors.New("--fail-on needs a severity (critical, high, medium or low), got an empty value")
		}
		isTable := scanOutputFormat == "" || scanOutputFormat == "table"

		var imageRef string
		if len(args) == 1 {
			imageRef = args[0]
		} else {
			data, err := configs.LoadConfig(configs.FileName)
			if err != nil {
				return err
			}
			if data.Sdkr.ImageName == "" {
				if isTable {
					pterm.Error.Printfln("image name (with optional tag) must be provided either as an argument or in the config")
				}
				return errors.New("image name (with optional tag) must be provided either as an argument or in the config")
			}
			imageRef = data.Sdkr.ImageName
		}

		if isTable {
			pterm.Info.Printf("Scanning Docker image %q...\n", imageRef)
		}
		return docker.Trivy(imageRef, docker.ScanOptions{
			Format: scanOutputFormat, FailOn: scanFailOn, IgnoreUnfixed: scanIgnoreUnfixed,
		}, useAI)
	},
	Example: `
 smurf sdkr scan my-image:latest
 smurf sdkr scan
 # In the second example, it will read IMAGE_NAME from the config file

 smurf sdkr scan my-image:latest -o json
 # Prints the trivy scan report as a JSON document

 smurf sdkr scan my-image:latest --fail-on high --ignore-unfixed
 # Exits 1 if the image has HIGH or CRITICAL issues that can be fixed

 smurf sdkr scan my-image:latest -o sarif > scan.sarif
 # Report for GitHub code scanning
`,
}

func init() {
	scanCmd.Flags().StringVarP(&scanOutputFormat, "output", "o", "table", "output format (table|json|sarif)")
	scanCmd.Flags().StringVar(&scanFailOn, "fail-on", "", "exit 1 if there are issues of this severity or higher (critical|high|medium|low), or if the OS is end of life")
	scanCmd.Flags().BoolVar(&scanIgnoreUnfixed, "ignore-unfixed", false, "leave out vulnerabilities that have no fix yet")
	scanCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")

	_ = scanCmd.RegisterFlagCompletionFunc("output", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return []string{"table", "json", "sarif"}, cobra.ShellCompDirectiveDefault
	})

	sdkrCmd.AddCommand(scanCmd)
}
