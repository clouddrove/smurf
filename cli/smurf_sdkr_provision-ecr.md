<!-- https://smurf.clouddrove.com/cli/smurf_sdkr_provision-ecr/ -->

## smurf sdkr provision-ecr

Build and push a Docker image to AWS ECR.

```
smurf sdkr provision-ecr [IMAGE_NAME[:TAG]] [flags]
```

### Examples

```

  # IMAGE_NAME can be in the form:
  #   123456789012.dkr.ecr.us-east-1.amazonaws.com/my-repo:python
  smurf sdkr provision-ecr 123456789012.dkr.ecr.us-east-1.amazonaws.com/my-repo:python \
      --no-cache \
      --build-arg key1=value1,key2=value2 \
      --target my-target \
      --platform linux/amd64 \
      --yes \
      --delete

```

### Options

```
      --ai                      To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
  -a, --build-arg stringArray   Set build-time variables (key=value). Repeat the flag or pass comma-separated pairs
      --cache string            Image reference that keeps the build cache in a registry, so a fresh CI runner reuses layers
      --context string          Build context directory (default: current directory)
  -d, --delete                  Delete the local image after pushing
  -f, --file string             Dockerfile path relative to context directory (default: 'Dockerfile')
  -h, --help                    help for provision-ecr
  -c, --no-cache                Do not use cache when building the image
  -p, --platform string         Platform for the image
  -t, --target string           Set the target build stage to build
      --timeout int             Build timeout in seconds (0 means no timeout)
  -y, --yes                     Push the image to ECR without confirmation
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf sdkr](smurf_sdkr.md)	 - Subcommand for Docker-related actions
