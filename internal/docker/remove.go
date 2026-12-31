package docker

import (
	"context"
	"fmt"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/pterm/pterm"
)

// RemoveImage removes the specified Docker image from the local Docker daemon.
// It displays a spinner with progress updates and prints the removal response messages.
// Upon successful completion, it prints a success message with the removed image tag.
func RemoveImage(imageTag string, useAI bool) error {
	ctx := context.Background()
	cli, err := client.NewClientWithOpts(clientOpts()...)
	if err != nil {
		pterm.Error.Printf("failed to create Docker client: %v\n", err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to create Docker client: %w", err)
	}

	spinner, _ := pterm.DefaultSpinner.Start("Removing " + imageTag + " from this computer...")

	_, err = cli.ImageRemove(ctx, imageTag, image.RemoveOptions{Force: true})
	if err != nil {
		_ = spinner.Stop()
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to remove the local Docker image: %w", err)
	}

	spinner.Success("Removed " + imageTag + " from this computer")
	return nil
}
