---
description: Build an image, push it and deploy it with Helm in one command, driven by smurf.yaml.
---

# Deploy

The `smurf deploy` command runs an end-to-end pipeline: build a Docker image, push it to a configured registry, and optionally deploy via Helm — all driven by `smurf.yaml`.

## Synopsis

```bash
smurf deploy [flags]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--timeout` | Timeout in seconds for the push, to any registry, and for the Helm operations (default `600`) |

## Prerequisites

- A valid `smurf.yaml` in the current directory (create one with `smurf init`)
- `imageName` set under `sdkr`
- One registry flag enabled (`awsECR`, `dockerHub`, `ghcrRepo`, or `gcpRepo`)
- For Helm deployment: `deployHelm: true` with `releaseName` and `chartName` set

## Workflow

```mermaid
flowchart TD
    A[Read smurf.yaml] --> B{Registry selected?}
    B -->|awsECR| C[Build + Push to ECR]
    B -->|dockerHub| D[Build + Push to Docker Hub]
    B -->|ghcrRepo| E[Build + Push to GHCR]
    B -->|gcpRepo| F[Build + Push to GCP]
    B -->|none| G[Skip push]
    C --> H{deployHelm?}
    D --> H
    E --> H
    F --> H
    G --> H
    H -->|yes| I[Update values.yaml image fields]
    I --> J{Release exists?}
    J -->|no| K[helm install]
    J -->|yes| L[helm upgrade]
    H -->|no| M[Done]
    K --> M
    L --> M
```

## Configuration example

```yaml
sdkr:
  awsECR: true
  imageName: "123456789012.dkr.ecr.us-east-1.amazonaws.com/my-app:v1.0.0"

selm:
  deployHelm: true
  releaseName: "my-app"
  namespace: "production"
  chartName: "./charts/my-app"
  fileName: "values.yaml"
```

## Usage

```bash
# Ensure config exists
smurf init

# Edit smurf.yaml with your registry and Helm settings, then:
smurf deploy
```

## Several services in one repository

Give every service a directory with its own `smurf.yaml`, and deploy only those that changed:

```bash
cd services/api
smurf deploy --changed-since "$LAST_DEPLOYED_COMMIT"
```

Nothing is built, pushed or deployed if the current directory, the chart, the charts it takes from `file://` paths and the values file are the same as in that commit. The step output `skipped` and the JSON field `data.skipped` say so.

Compare with the commit you deployed last, not only with the previous one. If a deployment fails and the next commit changes another service, the previous commit would hide that this one is still waiting.

## Registry behavior

| Flag | Registry | Image format |
|------|----------|--------------|
| `awsECR: true` | AWS ECR | `ACCOUNT.dkr.ecr.REGION.amazonaws.com/REPO:TAG` |
| `dockerHub: true` | Docker Hub | `username/image:tag` |
| `ghcrRepo: true` | GitHub Container Registry | `ghcr.io/owner/image:tag` |
| `gcpRepo: true` | GCP GCR / Artifact Registry | `gcr.io/project/image:tag` or `REGION-docker.pkg.dev/...` |

If no registry flag is set, Smurf skips the push step and logs a warning.

If more than one is `true`, `smurf deploy` prints a warning and uses the first one in the order above. An environment keeps the flags of the base section, so turn the base one off when it uses another registry:

```yaml
sdkr:
  dockerHub: true
  imageName: "myorg/my-app:dev"
environments:
  prod:
    sdkr:
      dockerHub: false
      awsECR: true
      imageName: "123456789012.dkr.ecr.us-east-1.amazonaws.com/my-app:v1.0.0"
```

## Helm integration

When `deployHelm: true`:

1. Smurf locates the values file. `fileName` is looked up in the current directory, then inside the chart directory, then beside it. Without `fileName`, it uses the `values.yaml` inside the chart, or else the one beside it
2. Updates `repository` and `tag` of the top-level `image` with the pushed image details. Other `image` blocks, such as those of sidecars, and comments stay as they are
3. Runs `helm install` if the release does not exist, otherwise `helm upgrade`

## GitHub Actions example

```yaml
name: Deploy

on:
  push:
    branches: [main]

jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7

      - name: Setup Smurf
        uses: clouddrove/smurf@v1.5.0
        with:
          version: v1.5.0

      - name: Configure AWS credentials
        uses: aws-actions/configure-aws-credentials@v6
        with:
          aws-access-key-id: ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws-secret-access-key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          aws-region: us-east-1

      - name: Deploy
        run: smurf deploy
```

## Related commands

- [Configuration](configuration.md) — full `smurf.yaml` reference
- [Docker (sdkr)](sdkr.md) — individual Docker commands
- [Helm (selm)](selm.md) — individual Helm commands
