<!-- https://smurf.clouddrove.com/cli/smurf_selm_plugin_install/ -->

## smurf selm plugin install

Install one or more Helm plugins (comma-separated).

```
smurf selm plugin install [PLUGINS] [flags]
```

### Examples

```

  smurf selm plugin install ./my-plugin
  # Helm 4 cannot check the signature of a plugin in a Git repository
  smurf selm plugin install https://github.com/databus23/helm-diff --verify=false
  
```

### Options

```
  -h, --help     help for install
      --verify   Check the signature of the plugin (Helm 4). Needs to be off for plugins in a Git repository (default true)
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf selm plugin](smurf_selm_plugin.md)	 - Manage Helm plugins
