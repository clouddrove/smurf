package sdkr

import (
	"github.com/clouddrove/smurf/configs"
	"github.com/spf13/cobra"
)

func sdkrBuildArgs() (map[string]string, error) {
	return configs.ParseCLIBuildArgs(configs.BuildArgs)
}

func buildArgsFrom(args []string) (map[string]string, error) {
	return configs.ParseCLIBuildArgs(args)
}

// addCacheFlag gives a command that builds an image the shared --cache flag.
func addCacheFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&configs.BuildCache, "cache", "", "Image reference that keeps the build cache in a registry, so a fresh CI runner reuses layers")
}
