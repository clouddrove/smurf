package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"oras.land/oras-go/v2/registry/remote/auth"
)

// RegistryHost returns the registry an image reference points to, which is
// docker.io when the reference names none.
func RegistryHost(image string) (string, error) {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return "", fmt.Errorf("invalid image reference %q: %w", image, err)
	}
	return reference.Domain(named), nil
}

func isGoogleRegistry(host string) bool {
	return host == "gcr.io" || strings.HasSuffix(host, ".gcr.io") || strings.HasSuffix(host, ".pkg.dev")
}

// CheckHubImage returns an error when the image belongs to a registry that has
// its own command, because that registry would receive the Docker Hub
// credentials. It is fine after a "docker login" to that registry, and so are
// private registries and localhost.
func CheckHubImage(image string) error {
	host, err := RegistryHost(image)
	if err != nil {
		return err
	}
	var instead string
	switch {
	case host == "ghcr.io":
		instead = `"smurf sdkr provision-ghcr", or ghcrRepo: true for "smurf deploy"`
	case strings.HasSuffix(host, ".azurecr.io"):
		instead = `"smurf sdkr push az" or "smurf sdkr provision-acr"`
	case strings.Contains(host, ".dkr.ecr."):
		instead = `"smurf sdkr push aws" or "smurf sdkr provision-ecr", or awsECR: true for "smurf deploy"`
	case isGoogleRegistry(host):
		instead = `"smurf sdkr push gcp" or "smurf sdkr provision-gcp", or gcpRepo: true for "smurf deploy"`
	default:
		return nil
	}
	if saved, err := savedLogin(context.Background(), host); err == nil && saved != auth.EmptyCredential {
		return nil
	}
	return fmt.Errorf("%s is on %s, not Docker Hub, so the Docker Hub credentials were not sent there: use %s, or run \"docker login %s\" first", image, host, instead, host)
}
