<!-- https://smurf.clouddrove.com/cli/smurf_mcp/ -->

## smurf mcp

Let AI agents inspect Terraform, Helm and images through smurf (read-only)

### Synopsis

Run a Model Context Protocol server on stdin and stdout.

An AI agent such as Claude Code, Cursor or Copilot starts this command itself and
can then plan Terraform, check drift, find out why a Helm release is failing, and
scan images. No tool changes infrastructure.

The server uses the kubeconfig context and cloud credentials of the environment
it is started in. Point it at the environment you want the agent to see.
Planning runs the providers and data sources in the configuration, so only use
it on Terraform code you trust.

```
smurf mcp [flags]
```

### Examples

```

  # Claude Code
  claude mcp add smurf -- smurf mcp

  # Cursor, VS Code and other clients: add to the MCP configuration
  { "mcpServers": { "smurf": { "command": "smurf", "args": ["mcp"] } } }

```

### Options

```
  -h, --help   help for mcp
```

### Options inherited from parent commands

```
      --env string   Environment defined in smurf.yaml to use (default: the SMURF_ENV variable)
```

### SEE ALSO

* [smurf](smurf.md)	 - Smurf is a tool for automating common commands across Terraform, Docker, and more
