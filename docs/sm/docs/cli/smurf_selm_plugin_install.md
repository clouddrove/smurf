## smurf selm plugin install

Install one or more Helm plugins (comma-separated).

```
smurf selm plugin install [PLUGINS] [flags]
```

### Examples

```

  smurf selm plugin install https://github.com/helm/helm-secrets
  smurf selm plugin install https://github.com/helm/helm-secrets,https://github.com/helm/helm-diff
  
```

### Options

```
  -h, --help   help for install
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf selm plugin](smurf_selm_plugin.md)	 - Manage Helm plugins

