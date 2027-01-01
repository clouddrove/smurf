<!-- https://smurf.clouddrove.com/cli/smurf_stf/ -->

## smurf stf

Subcommand for Terraform-related actions

### Synopsis

stf is a subcommand that groups various Terraform-related actions under a single command.

```
smurf stf [flags]
```

### Examples

```
smurf stf --help
```

### Options

```
  -h, --help   help for stf
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf](smurf.md)	 - Smurf is a tool for automating common commands across Terraform, Docker, and more
* [smurf stf apply](smurf_stf_apply.md)	 - Apply the changes required to reach the desired state of Terraform Infrastructure
* [smurf stf destroy](smurf_stf_destroy.md)	 - Destroy the Terraform Infrastructure
* [smurf stf drift](smurf_stf_drift.md)	 - Detect drift between state and infrastructure for Terraform
* [smurf stf fmt](smurf_stf_fmt.md)	 - Format the Terraform Infrastructure
* [smurf stf graph](smurf_stf_graph.md)	 - Generate a visual graph of Terraform resources
* [smurf stf import](smurf_stf_import.md)	 - Import existing infrastructure into Terraform state
* [smurf stf init](smurf_stf_init.md)	 - Initialize Terraform
* [smurf stf output](smurf_stf_output.md)	 - Generate output for the current state of Terraform Infrastructure
* [smurf stf plan](smurf_stf_plan.md)	 - Generate and show an execution plan for Terraform
* [smurf stf provision](smurf_stf_provision.md)	 - Its the combination of init, plan, apply, output for Terraform
* [smurf stf refresh](smurf_stf_refresh.md)	 - Update the state file of your infrastructure
* [smurf stf show](smurf_stf_show.md)	 - Show Terraform state or saved plan details
* [smurf stf state-list](smurf_stf_state-list.md)	 - List resources in the Terraform state
* [smurf stf state-pull](smurf_stf_state-pull.md)	 - Pull and display the current remote state
* [smurf stf state-push](smurf_stf_state-push.md)	 - Push local state to remote backend
* [smurf stf state-rm](smurf_stf_state-rm.md)	 - Remove resources from the Terraform state
* [smurf stf validate](smurf_stf_validate.md)	 - Validate Terraform changes
