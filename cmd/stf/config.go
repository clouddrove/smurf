package stf

import (
	"fmt"
	"os"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/clouddrove/smurf/cmd"
	"github.com/clouddrove/smurf/configs"
)

// applyConfig fills --dir, --var-file and --var from the stf section of
// smurf.yaml when they were not given. Every stf command takes its directory
// from here, so init, plan and state-rm cannot act on different ones.
func applyConfig(c *cobra.Command, args []string) error {
	cfg, err := cmd.CheckEnvironment(c)
	if err == nil && cfg == nil {
		cfg, err = configs.LoadOptionalConfig(configs.FileName)
	}
	if err != nil {
		return err
	}

	flags := c.Flags()
	varGiven, fileGiven := flags.Changed("var"), flags.Changed("var-file")
	if err := fillFlag(flags, "dir", cfg.Stf.Dir); err != nil {
		return err
	}
	// A saved plan already holds its variables, and show has no use for them.
	if c == showCmd || (c == applyCmd && (len(args) > 0 || applyPlanFile != "")) {
		return nil
	}
	if err := fillFlag(flags, "var-file", cfg.Stf.VarFiles...); err != nil {
		return err
	}
	// Terraform ranks variables above variable files, so with --var-file the
	// variables of smurf.yaml would win over a flag.
	if !fileGiven {
		if err := fillFlag(flags, "var", cfg.Stf.VarAssignments()...); err != nil {
			return err
		}
	}
	if len(cfg.Stf.Vars) > 0 && (varGiven || fileGiven) {
		pterm.Warning.WithWriter(os.Stderr).Println("The flags replace stf.vars of smurf.yaml, which is not used.")
	}
	return nil
}

// fillFlag sets a flag that the command has and that was not given.
func fillFlag(flags *pflag.FlagSet, name string, values ...string) error {
	if flags.Lookup(name) == nil || flags.Changed(name) {
		return nil
	}
	for _, v := range values {
		if v == "" {
			continue
		}
		if err := flags.Set(name, v); err != nil {
			return err
		}
	}
	return nil
}

// rejectExpandedGlob catches --dir infra/* without quotes. The shell turns that
// into one --dir and further arguments, and only the first directory would run.
func rejectExpandedGlob(c *cobra.Command, args []string) error {
	if len(args) > 0 && c.Flags().Changed("dir") {
		return fmt.Errorf("unexpected argument %q: repeat --dir, or quote the pattern as in --dir 'infra/*'", args[0])
	}
	return nil
}
