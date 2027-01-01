<!-- https://smurf.clouddrove.com/cli/smurf_completion_bash/ -->

## smurf completion bash

Generate the autocompletion script for bash

### Synopsis

Generate the autocompletion script for the bash shell.

This script depends on the 'bash-completion' package.
If it is not installed already, you can install it via your OS's package manager.

To load completions in your current shell session:

	source <(smurf completion bash)

To load completions for every new session, execute once:

#### Linux:

	smurf completion bash > /etc/bash_completion.d/smurf

#### macOS:

	smurf completion bash > $(brew --prefix)/etc/bash_completion.d/smurf

You will need to start a new shell for this setup to take effect.


```
smurf completion bash
```

### Options

```
  -h, --help              help for bash
      --no-descriptions   disable completion descriptions
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf completion](smurf_completion.md)	 - Generate the autocompletion script for the specified shell
