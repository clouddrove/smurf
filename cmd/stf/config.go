package stf

import (
	"fmt"
	"os"

	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/clouddrove/smurf/cmd"
	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/terraform"
)

// dependsOn is stf.dependsOn of smurf.yaml.
var dependsOn map[string][]string

// eachDir calls run for the one directory of --dir, or for several in the order
// of stf.dependsOn.
func eachDir(dirs []string, reverse bool, run func(dir string) error) error {
	if !terraform.SeveralDirs(dirs) {
		return run(dirs[0])
	}
	return terraform.InOrder(dirs, dependsOn, reverse, run)
}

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

	dependsOn = cfg.Stf.DependsOn
	terraform.Tool = cfg.Stf.Tool
	if err := rejectPattern(c, cfg.Stf.Dir); err != nil {
		return err
	}
	if err := fillFlag(c.Flags(), "dir", cfg.Stf.Dir); err != nil {
		return err
	}
	return applyConfigVars(c, args, cfg.Stf)
}

// applyConfigVars fills --var-file and --var.
func applyConfigVars(c *cobra.Command, args []string, stf configs.StfConfig) error {
	flags := c.Flags()
	varGiven, fileGiven := flags.Changed("var"), flags.Changed("var-file")
	// A saved plan already holds its variables, and show has no use for them.
	if c == showCmd || (c == applyCmd && (len(args) > 0 || applyPlanFile != "")) {
		return nil
	}
	if err := fillFlag(flags, "var-file", stf.VarFiles...); err != nil {
		return err
	}
	// Terraform ranks variables above variable files, so with --var-file the
	// variables of smurf.yaml would win over a flag.
	if !fileGiven {
		if err := fillFlag(flags, "var", stf.VarAssignments()...); err != nil {
			return err
		}
	}
	if len(stf.Vars) > 0 && (varGiven || fileGiven) {
		pterm.Warning.WithWriter(os.Stderr).Println("The flags replace stf.vars of smurf.yaml, which is not used.")
	}
	return nil
}

// rejectPattern catches a pattern in stf.dir for a command that works on one
// directory.
func rejectPattern(c *cobra.Command, pattern string) error {
	dir := c.Flags().Lookup("dir")
	if pattern == "" || dir == nil || dir.Changed || dir.Value.Type() != "string" || !terraform.SeveralDirs([]string{pattern}) {
		return nil
	}
	return fmt.Errorf("stf.dir in %s matches several directories, and %s works on one: add --dir", configs.FileName, c.Name())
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
