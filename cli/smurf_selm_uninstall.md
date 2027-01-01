<!-- https://smurf.clouddrove.com/cli/smurf_selm_uninstall/ -->

## smurf selm uninstall

Uninstall a Helm release and all its resources

### Synopsis

Uninstall a Helm release with the Kubernetes objects it installed. Objects with the
annotation "helm.sh/resource-policy: keep" stay in the cluster. A release that does
not exist is an error, unless you pass --ignore-not-found.

```
smurf selm uninstall [NAME] [flags]
```

### Examples

```

smurf selm uninstall my-release
# Uninstalls 'my-release' from the 'default' namespace

smurf selm uninstall my-release -n my-namespace
# Uninstalls 'my-release' from the 'my-namespace' namespace

smurf selm uninstall
# Reads NAME from the config file and uninstalls from the specified namespace or 'default' if not set

```

### Options

```
      --ai                 To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --cascade string     Delete cascading policy (background, foreground, orphan) (default "background")
  -h, --help               help for uninstall
      --ignore-not-found   Succeed when the release does not exist
  -n, --namespace string   Namespace of the release
      --no-hooks           Prevent hooks from running during uninstall
      --timeout duration   Time to wait for deletion (default 10m0s)
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf selm](smurf_selm.md)	 - Subcommand for Helm-related actions
