<!-- https://smurf.clouddrove.com/cli/smurf_selm_provision/ -->

## smurf selm provision

Lint a chart, then install or upgrade the release

```
smurf selm provision [RELEASE] [CHART] [flags]
```

### Examples

```

smurf selm provision my-release ./mychart
smurf selm provision
# In this example, it will read RELEASE and CHART from the config file
smurf selm provision my-release ./mychart -n custom-namespace -f values-prod.yaml

```

### Options

```
      --ai                 To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
  -h, --help               help for provision
  -n, --namespace string   Specify the namespace to provision the Helm chart
  -f, --values strings     Specify values in a YAML file (can specify multiple)
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf selm](smurf_selm.md)	 - Subcommand for Helm-related actions
