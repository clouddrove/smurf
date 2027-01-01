<!-- https://smurf.clouddrove.com/cli/smurf_stf_destroy/ -->

## smurf stf destroy

Destroy the Terraform Infrastructure

```
smurf stf destroy [flags]
```

### Examples

```

	# simple smurf stf destroy commad
	smurf stf destroy

	# Skip approval prompt
	smurf stf destroy --auto-approve

	# Specify a custom directory
	smurf stf destroy --dir=/path/to/terraform

	# Several directories, in the reverse order of stf.dependsOn in smurf.yaml
	smurf stf destroy --dir='infra/*'

	# Use variable files
	smurf stf destroy --var-file=production.tfvars
	smurf stf destroy --var-file=common.tfvars --var-file=production.tfvars

	# Use variables
	smurf stf destroy --var="environment=staging"
	
	# Combined usage
	smurf stf destroy --auto-approve --var-file=prod.tfvars --var="force_destroy=true"

```

### Options

```
      --ai                      To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --auto-approve            Skip interactive approval of plan before destroying
      --dir stringArray         Specify the directory containing Terraform configuration (can be repeated, or a quoted glob such as 'infra/*') (default [.])
  -h, --help                    help for destroy
      --lock                    Hold a state lock during the operation (disable with --lock=false) (default true)
      --lock-timeout duration   How long to wait for a state lock that another run holds, such as 5m (default: do not wait)
      --var stringArray         Specify a variable in 'NAME=VALUE' format
      --var-file stringArray    Specify a file containing variables
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf stf](smurf_stf.md)	 - Subcommand for Terraform-related actions
