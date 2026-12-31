### Using Smurf STF on local
Use `smurf stf <command>` to run Terraform commands. Supported commands include:

- **Help:** `smurf stf --help`
- **Initialize Terraform:** `smurf stf init`
- **Generate and Show Execution Plan:** `smurf stf plan`
- **Apply Terraform Changes:** `smurf stf apply`
- **Detect Drift in Terraform State:** `smurf stf drift`
- **Provision Terraform Environment:** `smurf stf provision`

The `provision` command for Terraform performs `init`, `plan`, `apply`, and `output`. Applying requires `--auto-approve` (default `false`); without it, `provision` stops after `plan` without touching infrastructure.

### Using Smurf STF in GitHub Action
### This GitHub Action installs Smurf, then Terraform init and validate run as regular steps.

```yaml
name: Smurf STF Workflow

on:
  push:
    branches:
      - main

jobs:
  terraform:
    runs-on: ubuntu-latest
    steps:
      - name: Checkout repository
        uses: actions/checkout@v7

      - name: Setup Smurf
        uses: clouddrove/smurf@v1.5.0

      - name: Smurf stf init
        working-directory: tf
        run: smurf stf init

      - name: Smurf stf validate
        working-directory: tf
        run: smurf stf validate
```

### All available commands in Smurf STF

| Command   | Description                          |
|-----------|--------------------------------------|
| `apply`    | Apply the changes required to reach the desired state of Terraform Infrastructure |
| `destroy` | Destroy the Terraform Infrastructure |
| `drift`    | Detect drift between state and infrastructure  for Terraform  |
| `fmt`   | Format the Terraform Infrastructure              |
| `graph` | Generate a visual graph of Terraform resources |
| `import` | Import existing infrastructure into Terraform state |
| `init` | Initialize Terraform             |
| `output` | Generate output for the current state of Terraform Infrastructure  |
| `plan` | Generate and show an execution plan for Terraform          |
| `provision` | Combination of init, plan, apply, and output for Terraform (apply requires `--auto-approve`) |
| `refresh` | Update the state file of your infrastructure |
| `show` | Show Terraform state or saved plan details |
| `state-list` | List resources in the Terraform state |
| `state-pull` | Pull and display the current remote state |
| `state-push` | Push local state to remote backend |
| `state-rm` | Remove resources from the Terraform state |
| `validate` | Validate  Terraform changes |

## JSON output for scripts and AI agents

`stf plan` and `stf drift` accept `-o json`. Stdout then holds exactly one JSON document and every log line goes to stderr. Exit codes do not change, including `--detailed-exitcode`.

```bash
smurf stf plan -o json --out=tfplan 2>/dev/null | jq '.data.summary'
```

```json
{
  "schema_version": 1,
  "command": "stf plan",
  "status": "ok",
  "data": {
    "has_changes": true,
    "summary": { "create": 0, "update": 1, "replace": 1, "delete": 0, "other": 0 },
    "changes": [
      { "address": "aws_db_instance.main", "type": "aws_db_instance", "action": "replace", "reason": "replace_because_cannot_update" },
      { "address": "aws_instance.web", "type": "aws_instance", "action": "update" }
    ],
    "output_changes": [],
    "plan_file": "tfplan"
  }
}
```

On failure `status` is `error` and `error` holds the message, with common credential formats redacted. Attribute values are never included, because they can hold secrets; use `smurf stf show --json` on a saved plan when you need them. `other` counts state-only changes such as `import` and `move`.
