<!-- https://smurf.clouddrove.com/cli/smurf_sdkr_cleanup/ -->

## smurf sdkr cleanup

Remove old images from a registry, except those in use.

### Synopsis

Cleanup lists the images of a repository that no rule keeps. It deletes them
only with --delete, and that cannot be undone.

These images always stay:
  - images that a Kubernetes cluster uses, also in earlier revisions of a
    Deployment, in a CronJob or in something scaled to zero
  - the newest ones (--keep)
  - images with a protected tag (--keep-tag)
  - images younger than --older-than
  - anything whose age is unknown, such as a build cache, a chart or a signature

It looks at the current cluster of the kubeconfig. If images of the repository
run in several clusters, name all of them with --kube-context.

```
smurf sdkr cleanup [REPOSITORY] [flags]
```

### Examples

```

smurf sdkr cleanup ghcr.io/my-org/my-app
# Lists what would be removed, and deletes nothing

smurf sdkr cleanup ghcr.io/my-org/my-app --keep 20 --older-than 30d --keep-tag 'v*' --delete

smurf sdkr cleanup ghcr.io/my-org/my-app --kube-context staging --kube-context production --delete
# Keeps what runs in either cluster

smurf sdkr cleanup -o json
# Takes the repository from imageName in smurf.yaml

```

### Options

```
      --ai                         To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --delete                     Delete the images. Without it they are only listed
  -h, --help                       help for cleanup
      --keep int                   How many of the newest images to keep (default 10)
      --keep-tag stringArray       Keep images with a tag that matches this pattern, for example 'v*' (can be repeated)
      --kube-context stringArray   Keep the images that this cluster of the kubeconfig uses (can be repeated, default: the current one)
      --no-cluster-check           Do not look for images that are in use
      --older-than string          Remove only images built longer ago than this, for example 30d or 12h
  -o, --output string              output format (table|json) (default "table")
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf sdkr](smurf_sdkr.md)	 - Subcommand for Docker-related actions
