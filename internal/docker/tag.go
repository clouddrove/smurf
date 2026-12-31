package docker

import (
	"context"
	"fmt"

	"github.com/clouddrove/smurf/internal/ai"
	"github.com/docker/docker/client"
	"github.com/pterm/pterm"
)

// TagImage tags a Docker image with the specified source and target tags.
// It prints a success message upon completion.
func TagImage(opts TagOptions, useAI bool) error {
	ctx := context.Background()
	cli, err := client.NewClientWithOpts(clientOpts()...)
	if err != nil {
		pterm.Error.Printf("Error creating Docker client: %v\n", err)
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("error creating Docker client: %w", err)
	}

	if err := cli.ImageTag(ctx, opts.Source, opts.Target); err != nil {
		ai.AIExplainError(useAI, err.Error())
		return fmt.Errorf("failed to tag image: %w", err)
	}

	pterm.Success.Printfln("Tagged %s as %s", opts.Source, opts.Target)
	return nil
}
