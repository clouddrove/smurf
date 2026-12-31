---
description: Plan, review and apply Terraform with Smurf. Apply exactly the reviewed plan, detect drift, and plan many directories at once.
---

# Terraform (stf)

The `stf` subcommand group wraps Terraform operations for infrastructure provisioning, state management, and drift detection.

## Synopsis

```bash
smurf stf <command> [flags] [args]
```

## OpenTofu

Every `stf` command can run OpenTofu instead of Terraform:

```yaml
stf:
  tool: tofu
```

`SMURF_STF_TOOL=tofu` does the same and wins over the file. Without either, smurf runs `terraform`, or `tofu` where only that is installed. The Docker image has Terraform only, so install OpenTofu in the job before you use it there.

## Commands

| Command | Description |
|---------|-------------|
| `init` | Initialize a Terraform working directory |
| `validate` | Validate Terraform configuration |
| `plan` | Generate an execution plan |
| `apply` | Apply changes to infrastructure |
| `destroy` | Destroy managed infrastructure |
| `output` | Read output values from state |
| `show` | Show state or saved plan details |
| `refresh` | Update state to match real infrastructure |
| `fmt` | Format Terraform files |
| `graph` | Generate a dependency graph |
| `drift` | Detect configuration drift |
| `import` | Import existing resources into state |
| `state-list` | List resources in state |
| `state-rm` | Remove a resource from state |
| `state-pull` | Pull remote state to stdout |
| `state-push` | Push local state to remote backend |
| `provision` | Run init → plan → apply → output (applying requires `--auto-approve`, default `false`) |

## Defaults from smurf.yaml

Every command takes its directory from `stf.dir` in `smurf.yaml` when `--dir` is not given. `plan`, `apply`, `destroy`, `drift`, `refresh`, `import`, `output` and `provision` also take `varFiles` and `vars`. With `--env prod`, they use the values of that environment:

```bash
smurf stf plan --env prod
smurf stf destroy --env prod
```

`apply` and `destroy` name the environment and the directory right before they ask for approval. See [Environments](configuration.md#environments) for the file and the exact order. Without a `smurf.yaml`, nothing changes.

## init

Initialize a Terraform working directory.

```bash
smurf stf init [flags]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--dir` | Terraform directory (default: current) |
| `--upgrade` | Upgrade modules and providers |
| `--reconfigure` | Reconfigure backend without copying state. Cannot be used with `--migrate-state` |
| `--migrate-state` | Copy existing state to the new backend. Terraform asks first, so without a terminal add `--force-copy` |
| `--force-copy` | Copy existing state to the new backend and answer yes to every question |
| `--backend-config` | Backend configuration (`KEY=VALUE`) |
| `--from-module` | Copy a module into the directory first. The other flags still apply |

```bash
smurf stf init --dir=./infra
smurf stf init --upgrade
smurf stf init --migrate-state --force-copy   # move state to a changed backend in CI
```

## validate

Validate Terraform configuration files.

```bash
smurf stf validate [flags]
```

```bash
smurf stf validate
smurf stf validate --dir=./infra
```

## plan

Generate and display an execution plan.

```bash
smurf stf plan [flags]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--dir` | Terraform directory |
| `--var` | Set variable (`NAME=VALUE`) |
| `--var-file` | Variable file path |
| `--out` | Save plan to file |
| `--destroy` | Create a destroy plan |
| `--target` | Target specific resource |
| `--refresh` | Refresh state before planning |
| `--parallel` | How many directories to plan at the same time (default 4) |
| `--detailed-exitcode` | Exit 2 when changes are pending |

```bash
smurf stf plan --dir=./infra --var="region=us-east-1"
smurf stf plan --out=reviewed.tfplan
smurf stf plan -o json
```

![The plan creates two resources and is saved to a file](img/plan.svg){ .term }

`--out` is relative to `--dir`. A file named with `--var-file` is looked up in `--dir` first, then in the current directory.

In CI, the plan also appears as a table in the job summary. See [Terraform plan summary](ci.md#terraform-plan-summary).

### Several directories

`stf plan` and `stf drift` accept `--dir` more than once, or a glob in quotes. A glob matches only directories that contain `.tf` files. `stf init` accepts the same.

To change several directories, see [apply in order](#apply-several-directories-in-order).

```bash
smurf stf init --dir 'infra/*'
smurf stf plan --dir 'infra/*'
smurf stf plan --dir network --dir database --parallel 2
smurf stf drift --dir 'infra/*' -o json
```

- Each directory is printed as one block, in order, followed by one line per directory.
- One failure does not stop the others. The exit code is `1` if any directory failed. With `--detailed-exitcode`, `stf plan` exits `2` if any has changes and none failed.
- `--var`, `--var-file` and `--target` apply to every directory. A variable file is looked up in each directory first.
- `--out tfplan` saves the plan of each directory inside it. See [apply](#apply) for how to use them.
- `stf.dir` in `smurf.yaml` can be a glob too. Commands other than `init`, `plan`, `drift`, `apply` and `destroy` then need `--dir`.

With `-o json`, `data` holds a `directories` list. This also applies when a glob matches a single directory:

```json
{
  "schema_version": 1,
  "command": "stf plan",
  "status": "error",
  "data": {
    "directories": [
      { "dir": "infra/app", "status": "ok", "report": { "has_changes": true, "summary": { "create": 1, "update": 0, "replace": 0, "delete": 0, "other": 0 }, "changes": [ { "address": "terraform_data.app", "type": "terraform_data", "action": "create" } ], "output_changes": [] } },
      { "dir": "infra/db", "status": "error", "error": "No value for required variable ..." }
    ]
  },
  "error": "1 of 2 directories failed: infra/db"
}
```

### Only what changed

`--changed-since` plans only the directories that differ from a Git branch, tag or commit:

```bash
smurf stf plan --dir 'infra/*' --changed-since origin/main
```

A directory counts as changed when one of these did:

- a file in it, including files that are not committed yet
- a local module it uses, also through another module
- a file it names with `./` or `../`, such as `file("${path.module}/../policy.json")`, or that it links to
- a file given with `--var-file`, or `smurf.yaml`

When both sides moved on, smurf compares with their last common commit, as a pull request does. Skipped directories are listed, with `-o json` under `unchanged`.

A directory that was deleted since then gives a warning, in the log, in the job summary and with `-o json` under `removed`. Deleting the code does not delete what it created: restore the directory, run `smurf stf destroy` in it, and only then delete it.

Two directories that share data through `terraform_remote_state` are not connected here: a change in one does not plan the other. `stf drift` has no such option, because it looks for changes that are not in Git.

## apply

Apply Terraform changes.

```bash
smurf stf apply [plan-file] [flags]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--auto-approve` | Skip interactive approval |
| `--dir` | Terraform directory |
| `--var` / `--var-file` | Input variables |
| `--target` | Target specific resource |

```bash
smurf stf apply --dir=./infra --auto-approve
```

To apply exactly the plan that was reviewed, name the file that `stf plan --out` saved:

```bash
smurf stf apply reviewed.tfplan --dir=./infra
```

![The two resources are created](img/apply.svg){ .term }

A plan file holds secrets in clear text. Delete it after the apply.

### Apply reviewed plans of several directories

```bash
smurf stf plan --dir 'infra/*' --out tfplan       # one plan in each directory
smurf stf apply --dir 'infra/*' --plan tfplan     # exactly those, in the order of stf.dependsOn
```

- `apply` does not ask, because the plans were already reviewed. Keep them as an artifact between the two jobs, with the path `infra/*/tfplan`.
- `plan` first removes the plans of an earlier run, so an old one is never applied. A directory without a plan, such as one that `--changed-since` skipped, is passed over.
- Terraform refuses a plan when the state has changed since.
- All plans are made before anything is applied. If one directory reads outputs of another, its plan holds the old values. Plan it again after the first apply.

### Apply several directories in order

When one directory uses what another creates, name that in `smurf.yaml`. Paths are relative to where you run smurf:

```yaml
stf:
  dependsOn:
    infra/database: ["infra/network"]
    infra/app: ["infra/database"]
```

```bash
smurf stf init --dir 'infra/*'
smurf stf apply --dir 'infra/*'      # network, database, app
smurf stf destroy --dir 'infra/*'    # app, database, network
```

- Each directory is planned right before it is applied, so it sees the new outputs of those before it. Without `--auto-approve`, each one asks.
- When a directory fails or is not approved, those that depend on it are skipped. The others still run, and the exit code is `1`.
- `dependsOn` only sets the order. A directory that `--dir` does not match is not applied.
- A circle, or a directory that does not exist, is an error before anything runs.
- A plan file and `--state` belong to one directory, and cannot be used with several.

A plan of all directories before the first apply can fail in those that need outputs which do not exist yet.

## destroy

Destroy managed infrastructure.

```bash
smurf stf destroy [flags]
```

```bash
smurf stf destroy --dir=./infra --auto-approve
```

Several directories are destroyed in the reverse of the [apply order](#apply-several-directories-in-order).

## output

Read output values from Terraform state.

```bash
smurf stf output [flags] [NAME]
```

## show

Display Terraform state or a saved plan file.

```bash
smurf stf show [plan-file] [flags]
```

**Examples:**

```bash
smurf stf show                          # current state
smurf stf show --json                   # state as JSON
smurf stf show reviewed.tfplan               # saved plan
smurf stf show --resource=aws_instance.web
smurf stf show --dir=environments/prod
```

Sensitive outputs and attributes show as `[sensitive value hidden]`. `--json` prints Terraform's own document with the values in clear text, so do not log it.

## drift

Detect drift between state and real infrastructure.

```bash
smurf stf drift [flags]
```

```bash
smurf stf drift --dir=./infra
smurf stf drift --dir=./infra -o json
smurf stf drift --dir='infra/*'          # several directories, see plan
```

![No drift detected](img/drift.svg){ .term }

A scheduled job turns red when there is drift, and lists it in the job summary:

```bash
smurf stf drift --dir='infra/*' --detailed-exitcode   # 0 = no drift, 1 = error, 2 = drift
```

Drift is everything a plan would change. Code that is merged but not applied yet counts too.

## import

Import existing infrastructure into Terraform state.

```bash
smurf stf import [flags] ADDRESS ID
```

**Examples:**

```bash
smurf stf import aws_instance.web i-1234567890abcdef0
smurf stf import module.vpc.aws_vpc.main vpc-12345678
smurf stf import --dir=./infra aws_s3_bucket.data my-bucket-name
```

## State management

### state-list

List all resources in the current state.

```bash
smurf stf state-list [--dir=PATH]
```

### state-rm

Remove a resource from state without destroying it.

```bash
smurf stf state-rm [flags] ADDRESS
```

```bash
smurf stf state-rm aws_instance.old
```

The state is first saved to `terraform.tfstate.backup.<time>` in the Terraform directory, also with a remote backend. If that fails, nothing is removed. Use `--backup=false` to skip it. The command exits 1 if any address could not be removed. The backup holds secrets in clear text, so do not commit it.

### state-pull

Pull the remote state and output to stdout.

```bash
smurf stf state-pull [flags]
```

### state-push

Push a local state file to the remote backend.

```bash
smurf stf state-push [flags] [PATH]
```

!!! warning
    State push can overwrite remote state. Use with caution and ensure no concurrent operations are running.

## provision

Run the full Terraform workflow in one command: init → plan → apply → output. Applying requires `--auto-approve` (default `false`); without it, `provision` stops after generating the plan and does not apply.

```bash
smurf stf provision [flags]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--dir` | Terraform directory |
| `--auto-approve` | Skip interactive approval and apply the plan (default `false`) |
| `--var` / `--var-file` | Input variables |
| `--upgrade` | Upgrade modules during init |
| `--out` | Save plan to file |

```bash
smurf stf provision
smurf stf provision --dir=./infra --auto-approve
```

## fmt

Format Terraform configuration files.

```bash
smurf stf fmt [flags]
```

A file that cannot be read, parsed or written is reported and the command exits 1. The other files are still formatted. `--recursive` skips hidden directories such as `.terraform`.

## graph

Generate a visual dependency graph of resources.

```bash
smurf stf graph [flags]
smurf stf graph | dot -Tpng -o graph.png
```

Only the graph, in DOT format, goes to stdout. Log lines go to stderr.

## AI-assisted mode

Many `stf` commands support an optional `--ai` flag that enables AI-powered error analysis when `OPENAI_API_KEY` is set:

```bash
export OPENAI_API_KEY=sk-...
smurf stf plan --ai
smurf stf apply --ai --auto-approve
```

See [Advanced](advanced.md) for details.

## GitHub Actions example

```yaml
jobs:
  terraform:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7

      - name: Setup Smurf
        uses: clouddrove/smurf@v1.5.0
        with:
          version: v1.5.0

      - name: Terraform init
        run: smurf stf init --dir=./infra

      - name: Terraform validate
        run: smurf stf validate --dir=./infra

      - name: Terraform plan
        run: smurf stf plan --dir=./infra

      - name: Terraform apply
        if: github.ref == 'refs/heads/main'
        run: smurf stf apply --dir=./infra --auto-approve
```

Or use the combined provision command:

```yaml
      - name: Terraform provision
        run: smurf stf provision --dir=./infra --auto-approve
```
