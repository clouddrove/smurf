### Using Smurf SELM on local
Use `smurf selm <command>` to run Helm commands. Supported commands include:

- **Help:** `smurf selm --help`
- **Create a Helm Chart:** `smurf selm create`
- **Install a Chart:** `smurf selm install`
- **Upgrade a Release:** `smurf selm upgrade`
- **Provision Helm Environment:** `smurf selm provision --help`

The `provision` command for Helm combines `install`, `upgrade`, `lint`, and `template`.

### Using Smurf SELM in GitHub Action
### This GitHub Action creates helm chart and renders chart templates.

```yaml
name: Smurf SELM Workflow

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

      - name: Smurf selm create
        run: |
          smurf selm create test-smurf

      - name: Smurf selm Template
        run: |
          smurf selm template my-release ./test-smurf
```

### All available commands in Smurf SELM

| Command   | Description                          |
|-----------|--------------------------------------|
| `create`    | Create a new Helm chart in the specified directory |
| `init` | Create a default smurf.yaml file with selm configuration |
| `install` | Install a Helm chart into a Kubernetes cluster         |
| `lint`    | Lint a Helm chart |
| `list`   | List all Helm releases                |
| `provision` | Combination of install, upgrade, lint, and template for Helm |
| `rollback` | Roll back a release to a previous revision           |
| `status` | Status of a Helm release  |
| `template` |  Render chart templates           |
| `uninstall` | Uninstall a Helm release  |
| `upgrade` | Upgrade a deployed Helm chart  |
| `repo add` | Add a chart repository |
| `repo update` | Update chart repositories |
| `pull` | Download a chart from a repository |
| `plugin install` | Install one or more Helm plugins (comma-separated) |
| `plugin list` | List all installed Helm plugins |
| `plugin uninstall` | Uninstall one or multiple Helm plugins |
| `debug` | Debug Helm repository configuration |
| `diff` | Show what an upgrade would change, without changing it |
| `history` | Show revision history for a release |

## JSON output for scripts and AI agents

`selm diff`, `selm upgrade` and `smurf deploy` accept `-o json`. Stdout then holds exactly one JSON document and every log line goes to stderr. Exit codes do not change.

```bash
smurf selm upgrade api ./chart --install -o json 2>/dev/null
```

```json
{
  "schema_version": 1,
  "command": "selm upgrade",
  "status": "error",
  "data": {
    "release": "api",
    "namespace": "prod",
    "revision": 4,
    "helm_status": "deployed",
    "chart": "api",
    "chart_version": "0.3.0",
    "unhealthy_pods": [
      { "name": "api-7d9f", "status": "ImagePullBackOff", "reason": "image ghcr.io/acme/api:v2.3.1 does not exist in the registry" }
    ]
  },
  "error": "timeout: resources not healthy after 2m0s"
}
```

- Decide on `status`, not `helm_status`. Helm records `deployed` once the manifests are accepted, even if the pods never start.
- `unhealthy_pods` is `null` when the pods could not be checked, and `[]` when they were checked and are healthy.
- `smurf deploy -o json` returns `image` and `release` (the object above). If the command failed and `image` is missing, the build or push failed; if it is present, the release did.
