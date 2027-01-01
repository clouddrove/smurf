<!-- https://smurf.clouddrove.com/cli/smurf_sdkr_push_hub/ -->

## smurf sdkr push hub

Push Docker images to Docker Hub or any other registry

### Synopsis


Push Docker images to Docker Hub, or to the registry in the image name, such as GitLab or Harbor.
The login is the one that "docker login" saved. For Docker Hub, DOCKER_USERNAME and DOCKER_PASSWORD come first:
  export DOCKER_USERNAME="your-username"
  export DOCKER_PASSWORD="your-password"

```
smurf sdkr push hub [IMAGE_NAME[:TAG]] [flags]
```

### Examples

```

  smurf sdkr push hub myapp:v1
  smurf sdkr push hub myapp:v1 --delete
  smurf sdkr push registry registry.gitlab.com/acme/app:v1

```

### Options

```
      --ai            To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
  -d, --delete        Delete the local image after pushing
  -h, --help          help for hub
      --timeout int   Timeout for the push operation in seconds (0 means no timeout)
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf sdkr push](smurf_sdkr_push.md)	 - Push cmd helps to push images to Docker Hub, ACR, GCR, ECR
