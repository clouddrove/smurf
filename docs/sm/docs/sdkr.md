---
description: Build, scan, tag and push container images with Smurf. Registry build cache, vulnerability gates, and pushes to Docker Hub, GHCR, ECR, ACR and Google Cloud.
---

# Docker (sdkr)

The `sdkr` subcommand group wraps Docker operations for building, scanning, tagging, and pushing container images to multiple registries.

## Synopsis

```bash
smurf sdkr <command> [flags] [args]
```

## Commands

| Command | Description |
|---------|-------------|
| `build` | Build a Docker image |
| `scan` | Scan an image for security vulnerabilities |
| `tag` | Tag a local image |
| `remove` | Remove a local image |
| `cleanup` | Remove old images from a registry, except those in use |
| `push` | Push to a registry (see subcommands) |
| `push aws` | Push to AWS ECR |
| `push az` | Push to Azure ACR |
| `push gcp` | Push to Google Container Registry / Artifact Registry |
| `push hub`, `push registry` | Push to Docker Hub or any other registry |
| `provision-acr` | Build and push to Azure ACR |
| `provision-ecr` | Build and push to AWS ECR |
| `provision-gcp` | Build and push to GCP GCR / Artifact Registry |
| `provision-hub` | Build and push to Docker Hub |
| `provision-ghcr` | Build and push to GitHub Container Registry |
| `init` | Generate Docker-focused `smurf.yaml` |

Each `provision-*` command builds then pushes (it does not scan). When run on a TTY it prompts `Proceed with push? [y/N]` before pushing; pass `--yes` to skip the prompt, for example in CI.

## build

Build a Docker image from a Dockerfile.

```bash
smurf sdkr build [IMAGE[:TAG]]
```

**Flags:**

| Flag | Description |
|------|-------------|
| `--context` | Build context directory |
| `-f, --file` | Path to Dockerfile, relative to the context directory |
| `--no-cache` | Disable build cache |
| `--target` | Multi-stage build target |
| `--platform` | Target platform (e.g. `linux/amd64`) |
| `--build-arg` | Build-time variables (`KEY=VALUE`) |
| `--cache` | Image reference that keeps the build cache in a registry, see [Faster builds in CI](#faster-builds-in-ci) |
| `--buildkit` | BuildKit is used when buildx is installed. `--buildkit` fails without it, `--buildkit=false` uses the classic builder |
| `--timeout` | Build timeout in seconds (default `1500`) |

**Examples:**

```bash
smurf sdkr build my-app:v1.0.0
smurf sdkr build --file docker/Dockerfile --no-cache my-app:latest
smurf sdkr build   # reads imageName from smurf.yaml
```

![Build output ending with BUILD SUCCESS, the platform and the size](img/build.svg){ .term }

### Faster builds in CI

A CI runner usually starts empty, so every build repeats every step. Keep the layers in your registry instead:

```bash
smurf sdkr build ghcr.io/myorg/my-app:v1.0.0 --cache ghcr.io/myorg/my-app:buildcache
```

The next runner that builds with the same `--cache` reuses each step whose inputs did not change, including the early stages of a multi-stage build. The end of the output shows how many steps that was:

```text
✓ Docker build completed successfully [steps from cache: 2] (9.265s)
```

Set it once in `smurf.yaml` and `build`, every `provision-*` command and `smurf deploy` use it:

```yaml
sdkr:
  imageName: ghcr.io/myorg/my-app:v1.0.0
  cache: ghcr.io/myorg/my-app:buildcache
```

- Without a tag, the cache is stored under `:buildcache`. It can never have the same name as the image.
- Docker must be logged in to the registry of the cache, for example with `docker login` or `docker/login-action`. The credentials in `smurf.yaml` are for pushing the image and are not used for the cache.
- If the cache cannot be read or saved, the build still succeeds and smurf prints a warning.
- The first time, smurf creates a buildx builder named `smurf`, because the default one cannot always store a cache in a registry. If you already selected another builder, or set `BUILDX_BUILDER`, smurf uses that one.
- The cache holds every stage of the build. Do not copy secrets into any stage, and keep the cache as private as the image.

BuildKit also allows `RUN --mount=type=cache` and `RUN --mount=type=secret` in a Dockerfile.

### Skip a build when nothing changed

```bash
smurf sdkr build my-api:v1 --context services/api --changed-since origin/main
```

If neither the build context nor the Dockerfile differs from that Git branch, tag or commit, nothing is built and the exit code is `0`. The step output `skipped` is `true` or `false`, so later steps know whether there is an image to push. See [Run only what changed](ci.md#run-only-what-changed).

## scan

Analyze a Docker image for known vulnerabilities before deployment.

```bash
smurf sdkr scan <IMAGE>
```

```bash
smurf sdkr scan my-app:v1.0.0
```

### Stop a pipeline on vulnerabilities

```bash
smurf sdkr scan hello:v1.0.0 --fail-on high --ignore-unfixed
```

![Scan output with the number of vulnerabilities and an error at the end](img/scan.svg){ .term }

This exits 1 if the image has HIGH or CRITICAL issues that already have a fix. It also fails when the operating system of the image is end of life, because such a scan finds nothing even if the image is unsafe.

An empty value, such as `--fail-on "$LEVEL"` with `LEVEL` unset, is an error, so the check is never skipped by accident.

`-o sarif` writes a report for GitHub code scanning, and `-o json` prints the full trivy report. In both cases stdout holds only the document.

## tag

Tag a local Docker image.

```bash
smurf sdkr tag <SOURCE> <TARGET>
```

```bash
smurf sdkr tag my-app:v1.0.0 ghcr.io/myorg/my-app:v1.0.0
```

Without arguments the source is `imageName` and the target is `targetImageTag` from `smurf.yaml`. A target such as `v1.0.0` tags the source image with `v1.0.0`; a target with a `/` or `:` is a full image reference.

## remove

Delete a local Docker image.

```bash
smurf sdkr remove <IMAGE>
```

## push

Push images to cloud registries. Each registry has its own subcommand:

```bash
smurf sdkr push aws <ECR_URL>
smurf sdkr push az <ACR_URL>
smurf sdkr push gcp <GCR_URL>
smurf sdkr push hub <IMAGE>
```

- `push aws` pushes to the registry in the image name. The AWS credentials must belong to that account, otherwise smurf stops before it creates a repository.
- `push az` pushes the local image with exactly the name you give, so `myregistry.azurecr.io/app:v1` and `app:v1` are two different images.
- `push gcp` with a short name needs `--project-id`. It tags the image as `us-central1-docker.pkg.dev/PROJECT/NAME`, as `provision-gcp` does. Artifact Registry expects a repository in the name, for example `my-repo/my-app:v1.0.0`.
- `push hub` pushes to Docker Hub, or to any other registry named in the image, such as GitLab, Harbor or `localhost`. `push registry` is the same command under a clearer name:

    ```bash
    docker login registry.gitlab.com
    smurf sdkr push registry registry.gitlab.com/acme/app:v1
    ```

- It uses the login that `docker login` saved for that registry. For Docker Hub, `DOCKER_USERNAME` and `DOCKER_PASSWORD` come first. For another registry they are used only without a saved login.
- Without a `docker login`, it refuses images on GHCR, ACR, ECR and Google registries, because they would receive your Docker Hub credentials, and names the command to use instead.

### Deploy exactly the image you pushed

After every push, smurf prints the digest and gives it to later steps as `digest` and `image` (`repository@sha256:...`). A tag can be moved to another image, a digest cannot.

![Push output ending with the digest of the image](img/push.svg){ .term }

 See [Use smurf in any CI system](ci.md#pass-the-pushed-image-to-later-steps).

## cleanup

Remove old images from a registry, except those in use.

```bash
smurf sdkr cleanup [REPOSITORY] [flags]
```

Without `--delete` it only lists what it would remove:

```bash
smurf sdkr cleanup ghcr.io/acme/api --keep 20 --older-than 30d --keep-tag 'v*'
smurf sdkr cleanup ghcr.io/acme/api --keep 20 --older-than 30d --keep-tag 'v*' --delete
```

!!! warning
    Deleting cannot be undone. Read the list before you add `--delete`.

An image is removed only if no rule keeps it. These stay:

| Kept | Option |
|---|---|
| Images a Kubernetes cluster uses | `--kube-context`, once for every cluster (default: the current one) |
| The newest images | `--keep` (default `10`) |
| Images with a matching tag | `--keep-tag`, can be repeated |
| Younger images | `--older-than`, such as `30d` or `12h` |
| Anything without a build date, such as a build cache, a chart, a signature or a reproducible build | always |

"In use" covers running pods, and everything that can start pods: earlier revisions of a Deployment, Jobs, CronJobs and workloads scaled to zero. An image that runs is also kept when its tag points to another image by now. If a cluster cannot be read, nothing is deleted. Use `--no-cluster-check` when no cluster runs the images.

Smurf compares the names of images. If your cluster pulls through a mirror with another host name, protect those images with `--keep-tag`.

| Registry | What it needs |
|---|---|
| Amazon ECR | AWS credentials with `ecr:BatchDeleteImage` |
| GitHub (GHCR) | `GITHUB_USERNAME`, and `GITHUB_TOKEN` with `read:packages` and `delete:packages` |
| Azure ACR, Harbor, GitLab and others | a `docker login` that may delete. A self-hosted registry must have deletion enabled |
| Docker Hub, Google | not supported. Docker Hub has no way to do it, and Artifact Registry has cleanup policies |

GitHub does not delete a public image with more than 5000 downloads. Such an image is listed as kept, with the reason, and the others are still removed.

With `-o json`, `data` holds the lists `remove` and `keep`, and `deleted` says whether it was done. The credentials need read access to pods, Deployments, ReplicaSets, StatefulSets, DaemonSets, Jobs and CronJobs in all namespaces.

## Provision commands

Provision commands combine build with push in a single step (no scan step). Each one prompts `Proceed with push? [y/N]` before pushing when run on a TTY; pass `--yes` to skip the prompt.

### provision-ecr

```bash
smurf sdkr provision-ecr [ACCOUNT.dkr.ecr.REGION.amazonaws.com/REPO:TAG]
```

Requires AWS credentials via environment variables or `smurf.yaml`.

```bash
export AWS_ACCESS_KEY_ID=...
export AWS_SECRET_ACCESS_KEY=...
export AWS_DEFAULT_REGION=us-east-1

smurf sdkr provision-ecr 123456789012.dkr.ecr.us-east-1.amazonaws.com/my-app:v1.0.0
```

### provision-acr

```bash
smurf sdkr provision-acr [REGISTRY.azurecr.io/REPO:TAG]
```

Requires Azure credentials (`AZURE_CLIENT_ID`, `AZURE_CLIENT_SECRET`, `AZURE_TENANT_ID`) or config fields.

### provision-gcp

```bash
smurf sdkr provision-gcp [gcr.io/PROJECT/REPO:TAG]
```

Supports `gcr.io/` and `*-docker.pkg.dev/` registries.

### provision-hub

Build and push to Docker Hub.

```bash
smurf sdkr provision-hub myorg/my-app:v1.0.0
```

### provision-ghcr

Build and push to GitHub Container Registry.

```bash
smurf sdkr provision-ghcr ghcr.io/myorg/my-app:v1.0.0
```

## Supported registries

Complete pipelines for each one: [Push to your registry](registries.md).

| Registry | Push command | Provision command |
|----------|-------------|-----------------|
| AWS ECR | `push aws` | `provision-ecr` |
| Azure ACR | `push az` | `provision-acr` |
| Google GCR / Artifact Registry | `push gcp` | `provision-gcp` |
| Docker Hub | `push hub` | `provision-hub` |
| GitHub Container Registry | `push registry` after `docker login ghcr.io` | `provision-ghcr` |
| GitLab, Harbor and any other | `push registry` | `provision-registry` |

## Using smurf.yaml

Generate a Docker config:

```bash
smurf sdkr init
```

```yaml
sdkr:
  imageName: "my-application"
  targetImageTag: "v1.0.0"
```

Then run provision without arguments:

```bash
smurf sdkr provision-ecr
```

## GitHub Actions example

```yaml
jobs:
  build-and-push:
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

      - name: Build and push to ECR
        run: smurf sdkr provision-ecr
```

See [Configuration](configuration.md) for the full `smurf.yaml` reference.
