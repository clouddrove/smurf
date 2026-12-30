package sdkr

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/docker"
	"github.com/pterm/pterm"
	"github.com/spf13/cobra"
)

// provisionEcrCmd orchestrates the steps to build a Docker image locally,
// and then push it to AWS ECR.
// It relies on config defaults or command-line flags for region, repository,
// and other Docker build settings.
var provisionEcrCmd = &cobra.Command{
	Use:          "provision-ecr [IMAGE_NAME[:TAG]]",
	Short:        "Build and push a Docker image to AWS ECR.",
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		var imageRef string
		if len(args) == 1 {
			imageRef = args[0]
		} else {
			data, err := configs.LoadConfig(configs.FileName)
			if err != nil {
				return err
			}
			if data.Sdkr.ImageName == "" {
				return errors.New("image name (with optional tag) must be provided either as an argument or in the config")
			}
			imageRef = data.Sdkr.ImageName
		}

		localImageName, localTag, parseErr := configs.ParseImage(imageRef)
		if parseErr != nil {
			return fmt.Errorf("invalid image format: %v", parseErr)
		}

		if localTag == "" {
			localTag = "latest"
		}

		accountID, ecrRegionName, ecrRepositoryName, ecrImageTag, parseErr := configs.ParseEcrImageRef(imageRef)
		if parseErr != nil {
			return parseErr
		}

		if accountID == "" || ecrRegionName == "" || ecrRepositoryName == "" || ecrImageTag == "" {
			return errors.New("invalid image reference: missing account ID, region, or repository name")
		}

		fullEcrImage := fmt.Sprintf(
			"%s.dkr.ecr.%s.amazonaws.com/%s:%s",
			accountID,
			ecrRegionName,
			ecrRepositoryName,
			ecrImageTag,
		)

		buildArgsMap, err := sdkrBuildArgs()
		if err != nil {
			return err
		}

		if configs.ContextDir == "" {
			wd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("failed to get current working directory: %w", err)
			}
			configs.ContextDir = wd
		}

		if configs.DockerfilePath == "" {
			configs.DockerfilePath = filepath.Join(configs.ContextDir, "Dockerfile")
		} else {
			configs.DockerfilePath = filepath.Join(configs.ContextDir, configs.DockerfilePath)
		}

		cache, err := configs.BuildCacheRef()
		if err != nil {
			return err
		}

		buildOpts := docker.BuildOptions{
			Cache:          cache,
			ContextDir:     configs.ContextDir,
			DockerfilePath: configs.DockerfilePath,
			NoCache:        configs.NoCache,
			BuildArgs:      buildArgsMap,
			Target:         configs.Target,
			Platform:       configs.Platform,
			Timeout:        time.Duration(configs.BuildTimeout) * time.Second,
		}

		if err := docker.Build(localImageName, localTag, buildOpts, useAI); err != nil {
			return fmt.Errorf("build failed: %v", err)
		}

		pushImage := imageRef
		if pushImage == "" {
			pushImage = fullEcrImage
		}

		if err := confirmPush(); err != nil {
			return err
		}

		pterm.Info.Printf("Pushing image %s to ECR...\n", pushImage)
		if err := docker.PushImageToECR(fullEcrImage, ecrRegionName, ecrRepositoryName, useAI); err != nil {
			return err
		}
		pterm.Success.Println("Push to ECR completed successfully.")

		if configs.DeleteAfterPush {
			pterm.Info.Printf("Deleting local image %s...\n", fullEcrImage)
			if err := docker.RemoveImage(fullEcrImage, useAI); err != nil {
				return err
			}
			pterm.Success.Println("Successfully deleted local image:", fullEcrImage)
		}

		pterm.Success.Println("ECR provisioning completed successfully.")
		return nil
	},
	Example: `
  # IMAGE_NAME can be in the form:
  #   123456789012.dkr.ecr.us-east-1.amazonaws.com/my-repo:python
  smurf sdkr provision-ecr 123456789012.dkr.ecr.us-east-1.amazonaws.com/my-repo:python \
      --no-cache \
      --build-arg key1=value1,key2=value2 \
      --target my-target \
      --platform linux/amd64 \
      --yes \
      --delete
`,
}

func init() {
	provisionEcrCmd.Flags().StringVarP(&configs.DockerfilePath, "file", "f", "", "Dockerfile path relative to context directory (default: 'Dockerfile')")
	provisionEcrCmd.Flags().BoolVarP(&configs.NoCache, "no-cache", "c", false, "Do not use cache when building the image")
	provisionEcrCmd.Flags().StringArrayVarP(&configs.BuildArgs, "build-arg", "a", []string{}, "Set build-time variables (key=value). Repeat the flag or pass comma-separated pairs")
	provisionEcrCmd.Flags().StringVarP(&configs.Target, "target", "t", "", "Set the target build stage to build")
	provisionEcrCmd.Flags().StringVarP(&configs.Platform, "platform", "p", "", "Platform for the image")

	provisionEcrCmd.Flags().StringVar(&configs.ContextDir, "context", "", "Build context directory (default: current directory)")
	provisionEcrCmd.Flags().IntVar(&configs.BuildTimeout, "timeout", 0, "Build timeout in seconds (0 means no timeout)")

	provisionEcrCmd.Flags().BoolVarP(&configs.ConfirmAfterPush, "yes", "y", false, "Push the image to ECR without confirmation")
	provisionEcrCmd.Flags().BoolVarP(&configs.DeleteAfterPush, "delete", "d", false, "Delete the local image after pushing")
	provisionEcrCmd.Flags().BoolVar(&useAI, "ai", false, "To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.")
	addCacheFlag(provisionEcrCmd)
	sdkrCmd.AddCommand(provisionEcrCmd)
}
