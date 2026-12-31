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
| `--dir` | Directory of a service with its own `smurf.yaml`. Can be repeated, or a pattern in quotes |
| `--parallel` | How many services to deploy at the same time (default `1`) |
| `--changed-since` | Skip what did not change since a Git branch, tag or commit |
| `--dry-run` | Build and change nothing, and show what the deploy would change in the cluster |
| `--comment` | With `--dry-run`, write the changes to the pull or merge request |
| `-o json` | Print one JSON document. Logs go to stderr |

## Prerequisites

- A valid `smurf.yaml` in the current directory (create one with `smurf init`)
- `imageName` set under `sdkr`
- One registry flag enabled (`awsECR`, `dockerHub`, `registry`, `ghcrRepo`, or `gcpRepo`)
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

Give every service a directory with its own `smurf.yaml`, and deploy them together:

```bash
smurf deploy --dir 'services/*'                 # one after the other
smurf deploy --dir 'services/*' --parallel 4    # four at a time
smurf deploy --dir services/api --dir services/web
```

- A pattern matches the directories that hold a `smurf.yaml`. Paths in that file are relative to it.
- One failure does not stop the others. The exit code is `1` if any service failed.
- The other flags, such as `--env` and `--timeout`, apply to every service.
- Each service runs on its own, so the credentials in one `smurf.yaml` are not used for another.
- With `-o json`, `data.services` lists each service with its `status` and the `data` of its deployment. The step outputs `image`, `digest` and `skipped` are not set, because they can describe only one.

When a service needs another one first, name it in its `smurf.yaml`. Paths are relative to that file:

```yaml
dependsOn: ["../database"]
```

The order holds with `--parallel` too: a service waits only for those it needs. If one of them fails, the service is skipped, and the others still run. A service that you did not choose with `--dir` is not deployed and not waited for.

Add `--changed-since` to deploy only those that changed:

```bash
smurf deploy --dir 'services/*' --changed-since "$LAST_DEPLOYED_COMMIT"
```

A service is not built, pushed or deployed if its directory, the chart, the charts it takes from `file://` paths and the values file are the same as in that commit. The JSON field `skipped` says so, and without `--dir` the step output `skipped` too.

Compare with the commit you deployed last, not only with the previous one. If a deployment fails and the next commit changes another service, the previous commit would hide that this one is still waiting.

## See the changes first

```bash
smurf deploy --dry-run
```

This compares the release in the cluster with what the deploy would install, new image included, as [`selm diff`](selm.md#diff) does. No image is built or pushed, and neither the cluster nor your values file changes. It needs read access to the cluster, and permission for a server-side dry run.

On a pull request, for each service that it changes:

```bash
smurf deploy --dir 'services/*' --changed-since origin/main --dry-run --comment
```

## Build settings

By default `smurf deploy` builds the `Dockerfile` in the current directory. `smurf.yaml` can say otherwise:

```yaml
sdkr:
  imageName: ghcr.io/acme/api:${GITHUB_SHA}
  ghcrRepo: true
  context: ../..                     # the root of the repository
  dockerfile: services/api/Dockerfile # inside the context
  target: production
  platform: linux/arm64
  buildArgs:
    NODE_ENV: production
```

`smurf sdkr build` and the `provision` commands read the same settings.

## Deploy by digest

A tag can be moved to another image, for example when two pipelines push `latest`. A digest cannot. To deploy exactly the image that was just pushed:

```yaml
selm:
  imageDigest: true
```

`image.tag` is then `v1.4.0@sha256:...`. An image that is pushed again under the same tag also starts new pods, which a plain tag does not do.

It is off by default, because some charts copy `image.tag` into a label, and Kubernetes refuses a label with a digest in it. `smurf deploy --dry-run` shows the plain tag, as nothing is pushed yet.

## Registry behavior

| Flag | Registry | Image format |
|------|----------|--------------|
| `awsECR: true` | AWS ECR | `ACCOUNT.dkr.ecr.REGION.amazonaws.com/REPO:TAG` |
| `dockerHub: true` | Docker Hub | `username/image:tag` |
| `registry: true` | The one in the image name, such as GitLab or Harbor, with your `docker login` | `registry.gitlab.com/group/project:tag` |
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
