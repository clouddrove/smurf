## smurf stf drift

Detect drift between state and infrastructure for Terraform

```
smurf stf drift [flags]
```

### Examples

```

	smurf stf drift
	smurf stf drift --dir=/path/to/terraform

	# One JSON document on stdout, for scripts and AI agents (logs go to stderr)
	smurf stf drift -o json
	
```

### Options

```
      --ai              To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --dir string      Specify the directory containing Terraform configuration (default ".")
  -h, --help            help for drift
  -o, --output string   output format (table|json) (default "table")
```

### SEE ALSO

* [smurf stf](smurf_stf.md)	 - Subcommand for Terraform-related actions

