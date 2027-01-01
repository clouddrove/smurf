<!-- https://smurf.clouddrove.com/cli/smurf_sdkr/ -->

## smurf sdkr

Subcommand for Docker-related actions

### Synopsis

sdkr is a subcommand that groups various Docker-related actions under a single command.

```
smurf sdkr [flags]
```

### Examples

```
smurf sdkr --help
```

### Options

```
  -h, --help   help for sdkr
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf](smurf.md)	 - Smurf is a tool for automating common commands across Terraform, Docker, and more
* [smurf sdkr build](smurf_sdkr_build.md)	 - Build a Docker image with the given name and tag.
* [smurf sdkr cleanup](smurf_sdkr_cleanup.md)	 - Remove old images from a registry, except those in use.
* [smurf sdkr init](smurf_sdkr_init.md)	 - Create a default smurf.yaml file with sdkr configuration
* [smurf sdkr provision-acr](smurf_sdkr_provision-acr.md)	 - Build and push a Docker image to Azure Container Registry.
* [smurf sdkr provision-ecr](smurf_sdkr_provision-ecr.md)	 - Build and push a Docker image to AWS ECR.
* [smurf sdkr provision-gcp](smurf_sdkr_provision-gcp.md)	 - Build and push a Docker image to Google Container Registry or Artifact Registry.
* [smurf sdkr provision-ghcr](smurf_sdkr_provision-ghcr.md)	 - Build and push a Docker image to GitHub Container Registry
* [smurf sdkr provision-hub](smurf_sdkr_provision-hub.md)	 - Build and push a Docker image to Docker Hub or any other registry.
* [smurf sdkr push](smurf_sdkr_push.md)	 - Push cmd helps to push images to Docker Hub, ACR, GCR, ECR
* [smurf sdkr remove](smurf_sdkr_remove.md)	 - Remove a Docker image from the local system.
* [smurf sdkr scan](smurf_sdkr_scan.md)	 - Scan a Docker image for known vulnerabilities.
* [smurf sdkr tag](smurf_sdkr_tag.md)	 - Tag a Docker image for a remote repository
