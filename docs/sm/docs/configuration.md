---
description: Every field of smurf.yaml, with environments for dev and prod, environment variables and credentials.
---

# smurf.yaml Configuration Reference

`smurf.yaml` is the shared configuration file read by `sdkr`, `selm`, `stf`, and `smurf deploy`. Its structure is defined by the `Config` struct in `configs/types.go`. If a required flag or environment variable is missing at runtime, the command falls back to the matching value in this file.

Generate a starter config with:

```bash
smurf init
```

> **Security warning**
> Never commit `smurf.yaml` to version control once it holds real credentials (Docker Hub tokens, GitHub tokens, AWS keys, Azure subscription/resource-group IDs, GCP service-account paths). Prefer environment variables, or the `${ENV_VAR}` interpolation described below, over plaintext secrets. `smurf init`, `smurf sdkr init`, and `smurf selm init` all create the file with permissions `0600` (owner read/write only) precisely because it can hold secrets, and all three refuse to run if `smurf.yaml` already exists, so they never silently overwrite your configuration.

## Credential fallback order

Smurf resolves credentials and defaults in this order:

1. **CLI flags** passed on the command line
2. **Environment variables** (for example `DOCKER_USERNAME`, `GITHUB_TOKEN`, `AWS_ACCESS_KEY_ID`)
3. **`smurf.yaml`** fields (this reference): the chosen [environment](#environments) first, then the base sections
4. **Cloud provider CLI defaults** (`~/.aws/credentials`, `gcloud auth`, Azure CLI session), where the underlying SDK supports it

## `${ENV_VAR}` interpolation

Every string field below is expanded against the process environment before use:

- Only the braced form `${VAR_NAME}` is recognized. Bare `$VAR_NAME` is left as a literal string.
- A referenced variable that is not set expands to an empty string.
- When a variable in `sdkr.imageName` or `selm.namespace` is not set, the name stays as it is written, for example `${TAG}`, and the command that uses it fails. Otherwise the image would become `latest`, or the release would go to `default`. `stf.dir` is an error when nothing is left of it.
- Any other `$` in the value (for example inside a password like `P@ss$word123`) is left untouched.

```yaml
sdkr:
  docker_password: "${DOCKER_PASSWORD}"
  awsAccessKey: "${AWS_ACCESS_KEY_ID}"
```

## `sdkr` section (`SdkrConfig`)

| Field (YAML key) | Type | Purpose |
|---|---|---|
| `docker_password` | string | Docker Hub password used by `sdkr push hub` / `provision-hub` when `DOCKER_PASSWORD` is not already set in the environment. |
| `docker_username` | string | Docker Hub username, same fallback behavior as `docker_password`. |
| `github_username` | string | GitHub username for GHCR auth (`GITHUB_USERNAME` fallback), used by `provision-ghcr` and `smurf deploy`. |
| `github_token` | string | GitHub personal access token with `write:packages` scope, used for GHCR auth (`GITHUB_TOKEN` fallback). |
| `provisionAcrRegistryName` | string | Azure Container Registry name, used by `provision-acr` when `--registry-name` is not passed. |
| `provisionAcrResourceGroup` | string | Azure resource group containing the registry, used by `provision-acr` when `--resource-group` is not passed. |
| `provisionAcrSubscriptionID` | string | Azure subscription ID, used by `provision-acr` when `--subscription-id` is not passed. |
| `provisionGcrProjectID` | string | GCP project ID, used as a fallback by `push gcp` when `--project-id` is not passed and no image argument is given (`provision-gcp` requires `--project-id` explicitly for short image names). |
| `google_application_credentials` | string | Path to a GCP service-account JSON key file; exported as `GOOGLE_APPLICATION_CREDENTIALS` if that variable is not already set. |
| `imageName` | string | Image name (optionally `name:tag`) used by `build`, `push`, and all `provision-*` commands when no image argument is given. |
| `targetImageTag` | string | Target used by `sdkr tag` when no target argument is given. A bare tag such as `v1.0.0` is applied to the repository of the source image. A value with a `/` or `:` is a full image reference. |
| `awsAccessKey` | string | Reserved for AWS access key ID. Currently only interpolated by `smurf init`/`sdkr init`; no command reads it back. AWS auth for ECR uses the standard AWS SDK credential chain (`AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`/`AWS_REGION` env vars, shared config, or IAM role) instead. |
| `awsSecretKey` | string | Reserved for AWS secret access key; same caveat as `awsAccessKey` above. |
| `awsRegion` | string | Reserved for AWS region; same caveat as `awsAccessKey` above. |
| `context` | string | Build context directory, used by `build`, every `provision-*` command and `smurf deploy` when `--context` is not passed. Relative to the directory smurf runs in, which is also the default. |
| `dockerfile` | string | Path of the Dockerfile inside `context` (default `Dockerfile`), used by the same commands when neither `--file` nor `--context` is passed. |
| `target` | string | Build stage to build, used when `--target` is not passed. |
| `platform` | string | Platform of the image, such as `linux/arm64`, used when `--platform` is not passed. |
| `buildArgs` | map | Build arguments, used when `--build-arg` is not passed. Docker keeps them in the image history, so do not put secrets here. |
| `cache` | string | Image reference that keeps the build cache in a registry, used by `build`, every `provision-*` command and `smurf deploy` when `--cache` is not passed. |
| `awsECR` | bool | When `true`, `smurf deploy` pushes to AWS ECR. |
| `dockerHub` | bool | When `true`, `smurf deploy` pushes to Docker Hub. |
| `registry` | bool | When `true`, `smurf deploy` pushes to the registry in `imageName`, such as GitLab or Harbor, with the login that `docker login` saved. |
| `ghcrRepo` | bool | When `true`, `smurf deploy` pushes to GitHub Container Registry. |
| `gcpRepo` | bool | When `true`, `smurf deploy` pushes to GCP (GCR or Artifact Registry). |

Only one of `awsECR` / `dockerHub` / `registry` / `ghcrRepo` / `gcpRepo` should be `true` at a time; `smurf deploy` picks the first matching registry in that order and prints a warning.

## `selm` section (`SelmConfig`)

| Field (YAML key) | Type | Purpose |
|---|---|---|
| `deployHelm` | bool | When `true`, `smurf deploy` installs or upgrades the Helm release after the image push completes. |
| `releaseName` | string | Helm release name used by `smurf deploy` (defaults to the chart's base name if empty). |
| `namespace` | string | Kubernetes namespace for the release (defaults to `default` if empty). |
| `chartName` | string | Path to the Helm chart to install/upgrade. |
| `valuesFiles` | list | More values files, applied after `fileName` in this order, such as one [encrypted with SOPS](selm.md#encrypted-values). |
| `kustomize` | string | Directory of a Kustomize component that [changes what the chart renders](selm.md#kustomize-patches) |
| `imageDigest` | bool | When `true`, `smurf deploy` sets `image.tag` to `TAG@sha256:...`, so the cluster runs [exactly the image that was pushed](deploy.md#deploy-by-digest). Default `false` |
| `updateCRDs` | bool | When `true`, also create and update the [CRDs of the chart](selm.md#custom-resource-definitions). Default `false` |
| `fileName` | string | Path to a values file to apply; if empty, `smurf deploy` uses the `values.yaml` inside the chart, or else the one next to it. |
| `atomic` | bool | When `true`, `smurf deploy` rolls back a Helm upgrade that fails, and removes an installation that fails. |
| `revision` | int | Revision number used as the fallback for `smurf selm rollback` when no `[REVISION]` argument is given. Not string-interpolated (it is an integer field). |

## `stf` section (`StfConfig`)

Optional. The `stf` commands also work without a `smurf.yaml`.

| Field (YAML key) | Type | Purpose |
|---|---|---|
| `dir` | string | Terraform directory, used by every `stf` command when `--dir` is not passed. Relative to the directory smurf runs in. |
| `varFiles` | list | Variable files, used when `--var-file` is not passed. Looked up in `dir` first, then in the current directory. |
| `vars` | map | Variables, used when neither `--var` nor `--var-file` is passed. Write lists and maps as a string: `zones: '["a", "b"]'`. |

Each flag replaces its own setting completely; values are not combined. `--var-file` also replaces `vars`, because Terraform ranks variables above variable files, and a flag has to win over this file. smurf prints a warning when `vars` is set but not used.

`TF_VAR_name` in the environment wins over `name` in `vars`. As always in Terraform, a variable file wins over `TF_VAR_name`.

`stf apply` with a saved plan uses only `dir`, because the plan already holds its variables. A misspelled field in this section is an error.

## Environments

`environments` holds what differs between, for example, staging and production. Each entry can override any field of `sdkr`, `selm` and `stf`:

```yaml
sdkr:
  ghcrRepo: true
  imageName: "ghcr.io/acme/api:v1.0.0"
  github_username: "acme"
  github_token: "${GITHUB_TOKEN}"

selm:
  deployHelm: true
  releaseName: "api"
  chartName: "./charts/api"
  namespace: "staging"
  fileName: "values-staging.yaml"

stf:
  # tool: tofu                     # OpenTofu instead of Terraform
  dir: "infra"
  varFiles: ["staging.tfvars"]
  vars:
    region: "eu-west-1"
  # dependsOn:                     # order for several directories
  #   infra/app: ["infra/network"]

environments:
  staging:            # the base sections, unchanged
  prod:
    selm:
      namespace: "prod"
      fileName: "values-prod.yaml"
    stf:
      varFiles: ["prod.tfvars"]
      vars:
        replicas: "3"  # region still comes from the base
```

Choose one with `--env` or the `SMURF_ENV` variable. The flag wins.

```bash
smurf stf init --env prod
smurf stf plan --env prod      # infra, prod.tfvars, region=eu-west-1, replicas=3
smurf stf apply --env prod     # shows the environment and directory, then asks
smurf deploy --env prod        # namespace prod, values-prod.yaml
```

- Only the fields an environment names change. An explicit `false`, `0`, `""` or `[]` counts and overrides the base.
- `vars` is merged by name. `vars: {}` removes the variables of the base.
- Without `--env` and `SMURF_ENV`, the base sections are used and `environments` is ignored.
- An unknown name, or a misspelled field in the chosen environment, is an error. smurf never falls back to the base silently.
- With an environment chosen, `selm` commands use its namespace and its `fileName` and `valuesFiles`, even if the release and chart are arguments. `--namespace` and `--values` win over them. Without an environment, they are read only by `smurf deploy`.
- Environments do not select a Terraform workspace or a backend. Use one directory per environment, or `stf init --reconfigure --backend-config`, to keep their states apart.

!!! warning
    In the example, both environments use the directory `infra`. They need separate state. Run `smurf stf init --reconfigure --backend-config=prod.hcl --env prod` before you switch, or give each environment its own `dir`.

## Complete annotated example

```yaml
sdkr:
  docker_username: "my-docker-username"
  docker_password: "${DOCKER_PASSWORD}"          # prefer env interpolation over plaintext
  github_username: "my-github-username"
  github_token: "${GITHUB_TOKEN}"
  provisionAcrRegistryName: "myacrregistry"
  provisionAcrResourceGroup: "my-resource-group"
  provisionAcrSubscriptionID: "xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
  provisionGcrProjectID: "my-gcr-project-id"
  google_application_credentials: "/path/to/service-account-key.json"
  imageName: "my-application"
  targetImageTag: "v1.0.0"
  awsAccessKey: "${AWS_ACCESS_KEY_ID}"
  awsSecretKey: "${AWS_SECRET_ACCESS_KEY}"
  awsRegion: "us-east-1"
  dockerfile: "Dockerfile"
  cache: "ghcr.io/my-org/my-application:buildcache"
  awsECR: false
  dockerHub: false
  ghcrRepo: false
  gcpRepo: false
selm:
  deployHelm: false
  releaseName: "my-release"
  namespace: "my-namespace"
  chartName: "./charts/my-app"
  fileName: ""
  revision: 0
```

## Worked examples

### ECR + Helm deploy

```yaml
sdkr:
  awsECR: true
  imageName: "123456789012.dkr.ecr.us-east-1.amazonaws.com/my-app:v1.0.0"
  dockerfile: "./Dockerfile"

selm:
  deployHelm: true
  releaseName: "my-app"
  namespace: "production"
  chartName: "./charts/my-app"
  fileName: "values.yaml"
```

```bash
smurf deploy
```

This builds the Docker image, pushes it to ECR, updates `image.repository` and `image.tag` in the values file, and installs or upgrades the Helm release.

### Docker Hub

```yaml
sdkr:
  dockerHub: true
  imageName: "myorg/my-app:v1.0.0"
  docker_username: "myorg"
  docker_password: "${DOCKER_PASSWORD}"
```

```bash
export DOCKER_PASSWORD="${{ secrets.DOCKER_PASSWORD }}"
smurf deploy
```

### GHCR

```yaml
sdkr:
  ghcrRepo: true
  imageName: "ghcr.io/myorg/my-app:v1.0.0"
  github_username: "myorg"
  github_token: "${GITHUB_TOKEN}"
```

## Per-subcommand init

Each subcommand group can also generate a focused config, with the same `0600` permissions and overwrite protection as `smurf init`:

```bash
smurf sdkr init   # Docker-focused smurf.yaml
smurf selm init   # Helm-focused smurf.yaml
```

Run `smurf init` to scaffold the full file (both sections at once), or `smurf sdkr init` / `smurf selm init` to scaffold only one section.
