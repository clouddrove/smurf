<!-- https://smurf.clouddrove.com/cli/smurf_stf_drift/ -->

## smurf stf drift

Detect drift between state and infrastructure for Terraform

```
smurf stf drift [flags]
```

### Examples

```

	smurf stf drift
	smurf stf drift --dir=/path/to/terraform

	# Several directories: repeat --dir, or quote a glob
	smurf stf drift --dir='infra/*'

	# In a scheduled job: exit 0 = no drift, 1 = error, 2 = drift
	smurf stf drift --dir='infra/*' --detailed-exitcode

	# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
	smurf stf drift -o json
	
```

### Options

```
      --ai                      To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --detailed-exitcode       Return exit code 2 when there is drift (0 = no drift, 1 = error)
      --dir stringArray         Specify the directory containing Terraform configuration (can be repeated, or a quoted glob such as 'infra/*') (default [.])
  -h, --help                    help for drift
      --lock-timeout duration   How long to wait for a state lock that another run holds, such as 5m (default: do not wait)
  -o, --output string           output format (table|json) (default "table")
      --parallel int            How many directories to check at the same time (default 4)
      --var stringArray         Specify a variable in 'NAME=VALUE' format
      --var-file stringArray    Specify a file containing variables
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf stf](smurf_stf.md)	 - Subcommand for Terraform-related actions
