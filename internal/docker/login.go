package docker

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/docker/docker/api/types/registry"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/credentials"
)

const dockerHub = "docker.io"

// savedLogin returns what "docker login" stored for a registry, also when a
// credential helper keeps it. It is empty without a login.
func savedLogin(ctx context.Context, host string) (auth.Credential, error) {
	store, err := credentials.NewStoreFromDocker(credentials.StoreOptions{})
	if err != nil {
		return auth.EmptyCredential, fmt.Errorf("cannot read the Docker login: %w", err)
	}
	login, err := store.Get(ctx, credentials.ServerAddressFromRegistry(host))
	if err != nil {
		return auth.EmptyCredential, fmt.Errorf("cannot read the Docker login for %s: %w", host, err)
	}
	return login, nil
}

// loginFor returns the login to push an image with. DOCKER_USERNAME and
// DOCKER_PASSWORD are usually for Docker Hub, so for another registry the saved
// login wins. A registry other than Docker Hub may need none.
func loginFor(ctx context.Context, image string) (registry.AuthConfig, error) {
	host, err := RegistryHost(image)
	if err != nil {
		return registry.AuthConfig{}, err
	}
	fromEnv := registry.AuthConfig{Username: os.Getenv("DOCKER_USERNAME"), Password: os.Getenv("DOCKER_PASSWORD")}
	hasEnv := fromEnv.Username != "" && fromEnv.Password != ""
	if hasEnv && host == dockerHub {
		return fromEnv, nil
	}
	saved, err := savedLogin(ctx, host)
	switch {
	case err == nil && saved != auth.EmptyCredential:
		return registry.AuthConfig{
			Username: saved.Username, Password: saved.Password,
			IdentityToken: saved.RefreshToken, RegistryToken: saved.AccessToken,
		}, nil
	case hasEnv:
		return fromEnv, nil
	case err != nil:
		return registry.AuthConfig{}, err
	case host == dockerHub:
		return registry.AuthConfig{}, errors.New(`missing required Docker Hub credentials: run "docker login", or set DOCKER_USERNAME and DOCKER_PASSWORD`)
	}
	return registry.AuthConfig{}, nil
}

// CheckLogin says before a long build that the push could not log in.
func CheckLogin(image string) error {
	if err := CheckHubImage(image); err != nil {
		return err
	}
	_, err := loginFor(context.Background(), image)
	return err
}
