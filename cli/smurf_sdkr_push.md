<!-- https://smurf.clouddrove.com/cli/smurf_sdkr_push/ -->

## smurf sdkr push

Push cmd helps to push images to Docker Hub, ACR, GCR, ECR

```
smurf sdkr push [flags]
```

### Examples

```
smurf sdkr push --help
```

### Options

```
  -h, --help   help for push
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf sdkr](smurf_sdkr.md)	 - Subcommand for Docker-related actions
* [smurf sdkr push aws](smurf_sdkr_push_aws.md)	 - Push Docker images to ECR
* [smurf sdkr push az](smurf_sdkr_push_az.md)	 - Push a Docker image to Azure Container Registry.
* [smurf sdkr push gcp](smurf_sdkr_push_gcp.md)	 - Push Docker images to Google Container Registry or Artifact Registry
* [smurf sdkr push hub](smurf_sdkr_push_hub.md)	 - Push Docker images to Docker Hub or any other registry
