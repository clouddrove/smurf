<!-- https://smurf.clouddrove.com/cli/smurf_sdkr_scan/ -->

## smurf sdkr scan

Scan a Docker image for known vulnerabilities.

```
smurf sdkr scan [IMAGE_NAME[:TAG]] [flags]
```

### Examples

```

 smurf sdkr scan my-image:latest
 smurf sdkr scan
 # In the second example, it will read IMAGE_NAME from the config file

 smurf sdkr scan my-image:latest -o json
 # Prints the trivy scan report as a JSON document

 smurf sdkr scan my-image:latest --fail-on high --ignore-unfixed
 # Exits 1 if the image has HIGH or CRITICAL issues that can be fixed

 smurf sdkr scan my-image:latest -o sarif > scan.sarif
 # Report for GitHub code scanning

```

### Options

```
      --ai               To enable AI help mode, export the OPENAI_API_KEY environment variable with your OpenAI API key.
      --fail-on string   exit 1 if there are issues of this severity or higher (critical|high|medium|low), or if the OS is end of life
  -h, --help             help for scan
      --ignore-unfixed   leave out vulnerabilities that have no fix yet
  -o, --output string    output format (table|json|sarif) (default "table")
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf sdkr](smurf_sdkr.md)	 - Subcommand for Docker-related actions
