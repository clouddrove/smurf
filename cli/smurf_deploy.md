<!-- https://smurf.clouddrove.com/cli/smurf_deploy/ -->

## smurf deploy

Deploy builds and pushes Docker image as per smurf.yaml, then optionally runs Helm deploy.

### Synopsis

Deploy reads smurf.yaml and runs the full pipeline: build the Docker image,
push it to whichever registry is enabled (awsECR, dockerHub, registry, ghcrRepo, or gcpRepo),
and then, if selm.deployHelm is true, install or upgrade the Helm release with the
new image repository and tag.

Use --timeout to control how long the push and Helm operations are allowed to run.

```
smurf deploy [flags]
```

### Examples

```

  # Run the full build, push, and Helm deploy pipeline using smurf.yaml
  smurf deploy

  # Use the "prod" environment of smurf.yaml
  smurf deploy --env prod

  # In a repository with several services, skip those that did not change
  smurf deploy --changed-since HEAD~1

  # Several services, each with its own smurf.yaml, two at a time
  smurf deploy --dir='services/*' --parallel 2

  # On a pull request: show what each changed service would change
  smurf deploy --dir='services/*' --changed-since origin/main --dry-run --comment

  # Override the timeout for push and Helm operations (in seconds)
  smurf deploy --timeout 900

  # One JSON document on stdout, for scripts and AI agents (logs go to stderr)
  smurf deploy -o json

```

### Options

```
      --ai                     To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --changed-since string   Do nothing when the current directory and the chart did not change since this Git branch, tag or commit
      --comment                With --dry-run, write the changes as a comment to the pull or merge request, and update it on the next run (GitHub Actions and GitLab CI)
      --dir stringArray        Deploy the service in this directory, which has its own smurf.yaml (can be repeated, or a quoted glob such as 'services/*')
      --dry-run                Build and change nothing, and show what the deploy would change in the cluster
  -h, --help                   help for deploy
  -o, --output string          output format (table|json) (default "table")
      --parallel int           How many services to deploy at the same time (default 1)
      --timeout int            Timeout in seconds for push and Helm operations (default 600)
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf](smurf.md)	 - Smurf is a tool for automating common commands across Terraform, Docker, and more
