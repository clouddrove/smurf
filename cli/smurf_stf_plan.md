<!-- https://smurf.clouddrove.com/cli/smurf_stf_plan/ -->

## smurf stf plan

Generate and show an execution plan for Terraform

```
smurf stf plan [flags]
```

### Examples

```

    smurf stf plan

    # Specify variables
    smurf stf plan --var="region=us-west-2"

    # Specify multiple variables
    smurf stf plan --var="region=us-west-2" --var="instance_type=t2.micro"

    # Specify a custom directory
    smurf stf plan --dir=/path/to/terraform/files

    # Several directories: repeat --dir, or quote a glob
    smurf stf plan --dir='infra/*'
    smurf stf plan --dir=network --dir=database --parallel=2

    # Only the directories that a pull request changes, also through a local module
    smurf stf plan --dir='infra/*' --changed-since=origin/main

    # Plan for destroy
    smurf stf plan --destroy

    # Target specific resources
    smurf stf plan --target=aws_instance.web
    smurf stf plan --target=module.vpc
    smurf stf plan --target=aws_instance.web --target=aws_security_group.web

    # Skip refresh
    smurf stf plan --refresh=false

    # Use custom state file
    smurf stf plan --state=/path/to/terraform.tfstate
    smurf stf plan --state=prod.tfstate

    # Combine with other flags
    smurf stf plan --target=aws_instance.web --destroy --var="instance_type=t2.micro" --refresh=false --state=prod.tfstate
    smurf stf plan --out=prod.plan --var-file=vars.tfvars

    # CI/CD: exit 0 = no changes, 1 = error, 2 = changes pending
    smurf stf plan --detailed-exitcode --out=tfplan --var-file=vars.tfvars

    # Show the changes in the pull request
    smurf stf plan --comment

    # One JSON document on stdout, for scripts and AI agents (logs go to stderr)
    smurf stf plan -o json
    
```

### Options

```
      --ai                      To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --changed-since string    Skip directories where nothing changed since this Git branch, tag or commit, also not in the local modules and files they use
      --comment                 Write the changes as a comment to the pull or merge request, and update it on the next run (GitHub Actions and GitLab CI)
      --destroy                 Generate a destroy plan
      --detailed-exitcode       Return exit code 2 when changes are pending (0 = no changes, 1 = error)
      --dir stringArray         Specify the directory containing Terraform files (can be repeated, or a quoted glob such as 'infra/*') (default [.])
  -h, --help                    help for plan
      --lock-timeout duration   How long to wait for a state lock that another run holds, such as 5m (default: do not wait)
      --out string              File to save the plan in. With several directories, its name inside each of them
  -o, --output string           output format (table|json) (default "table")
      --parallel int            How many directories to plan at the same time (default 4)
      --refresh                 Update state prior to checking for differences (default true)
      --state string            Path to read and save the Terraform state
      --target stringArray      Target specific resources, modules, or resources in modules
      --var stringArray         Specify a variable in 'NAME=VALUE' format
      --var-file stringArray    Specify a file containing variables
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf stf](smurf_stf.md)	 - Subcommand for Terraform-related actions
