package docker

import (
	"fmt"
	"strings"

	"github.com/clouddrove/smurf/internal/ai"
)

// PushImage pushes the specified Docker image to Docker Hub or another registry.
// It logs in, tags the image, and pushes it to the registry.
// It displays a spinner with progress updates and prints the push response messages.
func PushImage(opts PushOptions, useAI bool) error {
	if err := CheckHubImage(opts.ImageName); err != nil {
		return err
	}

	cli, ctx, cancel, err := initDockerClient(opts.Timeout)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	defer cancel()
	defer cli.Close()

	fmt.Printf("Preparing authentication...\n")
	login, err := loginFor(ctx, opts.ImageName)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}
	authStr, err := encodeAuthToBase64(login)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
		return err
	}

	return pushImage(cli, ctx, opts.ImageName, authStr)
}

// Helper functions
func isMeaningfulStatus(status string) bool {
	// Filter out noisy status messages
	meaningless := []string{"Image", "latest", "Mounted from"}
	for _, m := range meaningless {
		if strings.Contains(status, m) {
			return false
		}
	}
	return true
}

func hasSimilarStatus(statuses []string, newStatus string) bool {
	for _, status := range statuses {
		if strings.Contains(newStatus, status) || strings.Contains(status, newStatus) {
			return true
		}
	}
	return false
}
