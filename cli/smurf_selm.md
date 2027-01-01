<!-- https://smurf.clouddrove.com/cli/smurf_selm/ -->

## smurf selm

Subcommand for Helm-related actions

### Synopsis

selm is a subcommand that groups various Helm-related actions under a single command.

```
smurf selm [flags]
```

### Examples

```
smurf selm --help
```

### Options

```
  -h, --help   help for selm
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf](smurf.md)	 - Smurf is a tool for automating common commands across Terraform, Docker, and more
* [smurf selm create](smurf_selm_create.md)	 - Create a new Helm chart in the specified directory.
* [smurf selm diff](smurf_selm_diff.md)	 - Show what an upgrade would change, without changing it
* [smurf selm history](smurf_selm_history.md)	 - Show revision history for a release
* [smurf selm init](smurf_selm_init.md)	 - Create a default smurf.yaml file with selm configuration
* [smurf selm install](smurf_selm_install.md)	 - Install a Helm chart into a Kubernetes cluster.
* [smurf selm lint](smurf_selm_lint.md)	 - Lint a Helm chart.
* [smurf selm list](smurf_selm_list.md)	 - List Helm releases
* [smurf selm plugin](smurf_selm_plugin.md)	 - Manage Helm plugins
* [smurf selm provision](smurf_selm_provision.md)	 - Lint a chart, then install or upgrade the release
* [smurf selm pull](smurf_selm_pull.md)	 - Download a chart from a repository
* [smurf selm repo](smurf_selm_repo.md)	 - Add, update, or manage chart repositories
* [smurf selm rollback](smurf_selm_rollback.md)	 - Roll back a release to a previous revision
* [smurf selm status](smurf_selm_status.md)	 - Status of a Helm release.
* [smurf selm template](smurf_selm_template.md)	 - Render chart templates
* [smurf selm test](smurf_selm_test.md)	 - Run the tests of a deployed release
* [smurf selm uninstall](smurf_selm_uninstall.md)	 - Uninstall a Helm release and all its resources
* [smurf selm upgrade](smurf_selm_upgrade.md)	 - Upgrade a deployed Helm chart.
