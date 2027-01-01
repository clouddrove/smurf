<!-- https://smurf.clouddrove.com/cli/smurf_stf_graph/ -->

## smurf stf graph

Generate a visual graph of Terraform resources

```
smurf stf graph [flags]
```

### Examples

```

	smurf stf graph --dir <terraform-directory>
	smurf stf graph
	smurf stf graph | dot -Tpng -o graph.png
	
```

### Options

```
      --ai           To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --dir string   Specify the directory containing Terraform configurations (default ".")
  -h, --help         help for graph
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf stf](smurf_stf.md)	 - Subcommand for Terraform-related actions
