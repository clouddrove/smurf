package cmd

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/docker"
)

// BuildOptions says how to build the image: from the flags, and for those that
// are not given from smurf.yaml. Building without a smurf.yaml is normal.
func BuildOptions() (docker.BuildOptions, error) {
	none := docker.BuildOptions{}
	config, err := configs.LoadOptionalConfig(configs.FileName)
	if err != nil {
		return none, err
	}
	s := config.Sdkr

	contextDir, dockerfile := configs.ContextDir, configs.DockerfilePath
	if contextDir == "" {
		// The path of the Dockerfile in smurf.yaml belongs to the context there.
		contextDir, dockerfile = s.Context, cmp.Or(dockerfile, s.Dockerfile)
	}
	if contextDir, err = filepath.Abs(contextDir); err != nil {
		return none, fmt.Errorf("failed to get the current directory: %w", err)
	}
	dockerfile = cmp.Or(dockerfile, "Dockerfile")
	if !filepath.IsAbs(dockerfile) {
		dockerfile = filepath.Join(contextDir, dockerfile)
	}
	if _, err := os.Stat(dockerfile); os.IsNotExist(err) {
		return none, fmt.Errorf("dockerfile not found at %v", dockerfile)
	}

	buildArgs := s.BuildArgs
	if len(configs.BuildArgs) > 0 {
		if buildArgs, err = configs.ParseCLIBuildArgs(configs.BuildArgs); err != nil {
			return none, err
		}
	}
	return docker.BuildOptions{
		ContextDir:     contextDir,
		DockerfilePath: dockerfile,
		BuildArgs:      buildArgs,
		Target:         cmp.Or(configs.Target, s.Target),
		Platform:       cmp.Or(configs.Platform, s.Platform),
		Cache:          cmp.Or(configs.BuildCache, s.Cache),
		NoCache:        configs.NoCache,
		Timeout:        time.Duration(configs.BuildTimeout) * time.Second,
	}, nil
}
