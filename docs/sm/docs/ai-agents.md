---
description: Connect AI agents to Smurf through its read-only MCP server, or read its JSON output and exit codes. Agents can inspect and diff, not deploy.
---

# AI agents and automation

smurf gives scripts and AI agents the same answers it gives people, without anyone parsing terminal text.

| You want | Use |
|---|---|
| An agent that can investigate on its own | `smurf mcp` |
| A script or pipeline step that reads a result | `-o json` |
| A person to read why something failed | normal output, or `--ai` |

## MCP server

`smurf mcp` is a [Model Context Protocol](https://modelcontextprotocol.io) server. The agent starts it, so there is nothing to host.

=== "Claude Code"

    ```bash
    claude mcp add smurf -- smurf mcp
    ```

=== "Cursor, VS Code and others"

    ```json
    { "mcpServers": { "smurf": { "command": "smurf", "args": ["mcp"] } } }
    ```

Then ask, for example, "why is the `api` release in `prod` failing?".

| Tool | Answers |
|---|---|
| `helm_status` | Is this release healthy, and if not, which pods fail and why? |
| `helm_list` | What is deployed, and at which version? |
| `helm_diff` | What would this upgrade change? |
| `terraform_plan` | What would an apply change? |
| `terraform_drift` | Does the real infrastructure still match the code? |
| `docker_scan` | Which vulnerabilities does this image have, and what fixes them? |

### Safety

- **Every tool is read-only.** There is no tool to apply, upgrade, push or delete.
- **Terraform attribute values are never returned**, because they can hold secrets. Common credential formats in error text are masked.
- **`helm_diff` masks the values of Secrets.** It still shows which keys change. A credential in another object, such as a ConfigMap, is masked only when its name or format gives it away.
- **It uses your current access.** The server sees the kubeconfig context and cloud credentials of the shell that started it. For production, start it with read-only credentials.
- **Planning runs code.** Terraform runs the providers and data sources in the configuration, so only point it at code you trust.

## Instructions for your agent

[AGENTS.md](https://github.com/clouddrove/smurf/blob/master/AGENTS.md) tells an agent to inspect first and to ask before it changes anything. Copy the first part into the instructions of your own repository. [llms.txt](https://smurf.clouddrove.com/llms.txt) lists this documentation for LLM tools.

## JSON output

![A failed deploy as JSON, with the pod and the reason](img/json-failure.svg)

`stf plan`, `stf drift`, `selm diff`, `selm upgrade` and `deploy` accept `-o json`. Stdout holds one document and logs go to stderr:

```json
{
  "schema_version": 1,
  "command": "selm upgrade",
  "status": "error",
  "data": { "release": "api", "unhealthy_pods": [ { "name": "api-7d9f", "status": "ImagePullBackOff", "reason": "..." } ] },
  "error": "timeout: resources not healthy after 2m0s"
}
```

With several directories, `stf plan` and `stf drift` put a `directories` list in `data`. See [Several directories](stf.md#several-directories).

Fields may be added at any time. `schema_version` changes only when a field is removed or changes meaning.

```bash
# Stop a pipeline when the plan would delete or replace anything
smurf stf plan -o json --out=tfplan 2>/dev/null \
  | jq -e '.status == "ok" and .data.summary.delete == 0 and .data.summary.replace == 0'
```

| Exit code | Meaning |
|---|---|
| `0` | Success |
| `1` | Failed; `status` is `error` |
| `2` | Only `stf plan` and `selm diff` with `--detailed-exitcode`: succeeded, with changes pending |
