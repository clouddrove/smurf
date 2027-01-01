<!-- https://smurf.clouddrove.com/cli/smurf_stf_init/ -->

## smurf stf init

Initialize Terraform

### Synopsis

Initialize a Terraform working directory.
		   This command performs several initialization steps including:
        		- Download and install provider plugins
				- Initialize backend configuration
				- Download and install modules
				- Set up workspace configuration

```
smurf stf init [flags]
```

### Examples

```

 # Basic initialization
  smurf stf init

  # Several directories: repeat --dir, or quote a glob
  smurf stf init --dir='infra/*'

  # Initialize with backend configuration file
  smurf stf init --backend-config=backend.hcl

  # Initialize with multiple backend config files
  smurf stf init --backend-config=backend.hcl --backend-config=prod-backend.hcl

  # Reconfigure backend (ignore existing config)
  smurf stf init --reconfigure

  # Migrate state to new backend (Terraform asks before it copies)
  smurf stf init --migrate-state

  # Migrate state without questions, for example in CI
  smurf stf init --migrate-state --force-copy

  # Initialize from module source
  smurf stf init --from-module=github.com/terraform-aws-modules/terraform-aws-vpc

  # Skip downloading modules
  smurf stf init --get=false

```

### Options

```
      --ai                           Enable AI help mode (requires OPENAI_API_KEY)
      --backend                      Configure backend (disable with --backend=false) (default true)
      --backend-config stringArray   Path to backend configuration file (can be used multiple times)
      --dir stringArray              Directory containing Terraform files (can be repeated, or a quoted glob such as 'infra/*') (default [.])
      --force-copy                   Migrate existing state to new backend and answer yes to every question about copying it
      --from-module string           Copy the source module into the target directory
      --get                          Download and install modules (default true)
  -h, --help                         help for init
      --migrate-state                Migrate existing state to new backend (without a terminal, add --force-copy). Cannot be used with --reconfigure
      --reconfigure                  Reconfigure backend, ignoring existing configuration
      --upgrade                      Upgrade installed modules and plugins
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf stf](smurf_stf.md)	 - Subcommand for Terraform-related actions
