package docker

import (
	"context"
	"errors"
	"fmt"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/containerregistry/armcontainerregistry"
	"github.com/clouddrove/smurf/configs"
	"github.com/clouddrove/smurf/internal/ai"
	"github.com/docker/docker/api/types/registry"
	"github.com/docker/docker/client"
	"github.com/pterm/pterm"
)

// PushImageToACR tags a local image for an Azure Container Registry and pushes it.
func PushImageToACR(subscriptionID, resourceGroupName, registryName, imageName string, useAI bool) error {
	err := pushToACR(context.Background(), subscriptionID, resourceGroupName, registryName, imageName)
	if err != nil {
		ai.AIExplainError(useAI, err.Error())
	}
	return err
}

func pushToACR(ctx context.Context, subscriptionID, resourceGroupName, registryName, imageName string) error {
	pterm.Info.Printfln("Logging in to the Azure registry %s...", registryName)
	login, err := acrLogin(ctx, subscriptionID, resourceGroupName, registryName)
	if err != nil {
		return err
	}
	source, target, err := configs.AcrImageReferences(imageName, login.ServerAddress)
	if err != nil {
		return fmt.Errorf("failed to prepare image references: %w", err)
	}

	cli, err := client.NewClientWithOpts(clientOpts()...)
	if err != nil {
		return fmt.Errorf("failed to create Docker client: %w", err)
	}
	defer cli.Close()
	if err := cli.ImageTag(ctx, source, target); err != nil {
		return fmt.Errorf("failed to tag the image: %w", err)
	}
	auth, err := encodeAuthToBase64(login)
	if err != nil {
		return fmt.Errorf("failed to encode authentication credentials: %w", err)
	}
	return pushImage(cli, ctx, target, auth)
}

// acrLogin gets the address and the admin user of a registry from Azure.
func acrLogin(ctx context.Context, subscriptionID, resourceGroupName, registryName string) (registry.AuthConfig, error) {
	none := registry.AuthConfig{}
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return none, fmt.Errorf("failed to authenticate with Azure: %w", err)
	}
	registries, err := armcontainerregistry.NewRegistriesClient(subscriptionID, cred, nil)
	if err != nil {
		return none, fmt.Errorf("failed to create registry client: %w", err)
	}
	details, err := registries.Get(ctx, resourceGroupName, registryName, nil)
	if err != nil {
		return none, fmt.Errorf("failed to retrieve registry details: %w", err)
	}
	if details.Properties == nil || details.Properties.LoginServer == nil {
		return none, fmt.Errorf("azure returned no address for the registry %s", registryName)
	}
	admin, err := registries.ListCredentials(ctx, resourceGroupName, registryName, nil)
	if err != nil {
		return none, fmt.Errorf("failed to retrieve registry credentials: %w", err)
	}
	if admin.Username == nil || len(admin.Passwords) == 0 || admin.Passwords[0].Value == nil {
		return none, errors.New("registry credentials are not available")
	}
	return registry.AuthConfig{Username: *admin.Username, Password: *admin.Passwords[0].Value, ServerAddress: *details.Properties.LoginServer}, nil
}
