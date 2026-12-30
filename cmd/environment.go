package cmd

import (
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/result"
)

func init() {
	RootCmd.PersistentFlags().StringVar(&configs.Environment, "env", "",
		"Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)")
}

// CheckEnvironment stops a command whose chosen environment does not exist. A
// command that gets everything from arguments never reads smurf.yaml, and would
// otherwise ignore a misspelled name. It returns nil when none is chosen.
func CheckEnvironment(c *cobra.Command) (*configs.Config, error) {
	if c.Flags().Changed("env") && configs.Environment == "" {
		return nil, errors.New("--env needs a name, got an empty value")
	}
	// The init commands of sdkr and selm create smurf.yaml.
	if configs.EnvironmentName() == "" || (c.Name() == "init" && c.Parent().Name() != "stf") {
		return nil, nil
	}
	return configs.LoadConfig(configs.FileName)
}

// Report returns err, after printing it as a document when the command was
// asked for JSON. It is for failures that happen before RunE.
func Report(c *cobra.Command, err error) error {
	if f := c.Flags().Lookup("output"); err != nil && f != nil && f.Value.String() == "json" {
		name := strings.TrimPrefix(c.CommandPath(), RootCmd.Name()+" ")
		return result.Run(name, func() (any, error) { return nil, err })
	}
	return err
}
