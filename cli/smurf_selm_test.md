<!-- https://smurf.clouddrove.com/cli/smurf_selm_test/ -->

## smurf selm test

Run the tests of a deployed release

### Synopsis

Run the tests of a deployed release, as "helm test" does.
A test is an object in the chart with the annotation "helm.sh/hook: test", usually a pod that calls the application. Its log is printed, and the command fails when a test does.
Without an argument, the release is the one in smurf.yaml.

```
smurf selm test [RELEASE] [flags]
```

### Examples

```

# Check the application after a deploy
smurf selm test my-release -n prod

# Release and namespace from smurf.yaml
smurf selm test

# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
smurf selm test my-release -o json

```

### Options

```
      --ai                 To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
  -h, --help               help for test
  -n, --namespace string   Namespace of the release (default: the one in smurf.yaml, or "default")
  -o, --output string      output format (table|json) (default "table")
      --timeout int        Time in seconds to wait for each test (default 300)
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf selm](smurf_selm.md)	 - Subcommand for Helm-related actions
