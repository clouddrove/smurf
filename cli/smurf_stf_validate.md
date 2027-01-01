<!-- https://smurf.clouddrove.com/cli/smurf_stf_validate/ -->

## smurf stf validate

Validate Terraform changes

```
smurf stf validate [flags]
```

### Examples

```

 smurf stf validate
 smurf stf validate --dir=/path/to/terraform/files

```

### Options

```
      --ai           To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --dir string   Directory containing Terraform files (default is current directory) (default ".")
  -h, --help         help for validate
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf stf](smurf_stf.md)	 - Subcommand for Terraform-related actions
