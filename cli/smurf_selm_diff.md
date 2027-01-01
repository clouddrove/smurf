<!-- https://smurf.clouddrove.com/cli/smurf_selm_diff/ -->

## smurf selm diff

Show what an upgrade would change, without changing it

### Synopsis

Compare the deployed release with what "smurf selm upgrade" would send to the
cluster. Nothing is changed. Pass the same values flags as for the upgrade.

A release that does not exist shows every object as added. The values of a Secret
are never shown, only that a key was added, changed or removed.

The comparison is with the manifest Helm stored, so a change somebody made with
kubectl does not appear. Helm hooks and the crds directory of a chart are left out.

```
smurf selm diff [RELEASE] [CHART] [flags]
```

### Examples

```

			# See what an upgrade would change
			smurf selm diff my-release ./mychart -n prod -f values-prod.yaml

			# Release, chart and namespace from smurf.yaml
			smurf selm diff

			# CI/CD: exit 0 = no changes, 1 = error, 2 = changes pending
			smurf selm diff my-release ./mychart --detailed-exitcode

			# Show the changes in the pull request
			smurf selm diff my-release ./mychart --comment

			# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
			smurf selm diff my-release ./mychart -o json
	
```

### Options

```
      --ai                    To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --comment               Write the changes as a comment to the pull or merge request, and update it on the next run (GitHub Actions and GitLab CI)
      --detailed-exitcode     Return exit code 2 when changes are pending (0 = no changes, 1 = error)
  -h, --help                  help for diff
      --kustomize string      Directory of a Kustomize component that changes what the chart renders
  -n, --namespace string      Namespace of the release (default: the one in smurf.yaml, or "default")
  -o, --output string         output format (table|json) (default "table")
      --repo-url string       Helm repository URL
      --set strings           Set values on the command line (can specify multiple or separate values with commas: key1=val1,key2=val2)
      --set-literal strings   Set literal values on the command line (values are always treated as strings)
      --update-crds           Also create and update the CRDs in the crds directory of the chart, which the whole cluster shares
  -f, --values strings        Specify values in a YAML file (can specify multiple)
      --version string        Helm chart version
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf selm](smurf_selm.md)	 - Subcommand for Helm-related actions
