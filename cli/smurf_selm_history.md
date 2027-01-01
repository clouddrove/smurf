<!-- https://smurf.clouddrove.com/cli/smurf_selm_history/ -->

## smurf selm history

Show revision history for a release

```
smurf selm history [RELEASE] [flags]
```

### Examples

```

# Show history for a release
smurf selm history my-release

# Show last 5 revisions
smurf selm history my-release --max 5

# Show history as a JSON document
smurf selm history my-release -o json

```

### Options

```
      --ai                 To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
  -h, --help               help for history
      --max int            maximum number of revisions to show (default 256)
  -n, --namespace string   namespace of the release
  -o, --output string      output format (table|json|yaml) (default "table")
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf selm](smurf_selm.md)	 - Subcommand for Helm-related actions
