---
description: Run Smurf in GitLab CI, CircleCI, Jenkins or GitHub Actions, with failure reports, step outputs and a registry build cache.
---

# Use smurf in any CI system

smurf is one binary and one container image, so it runs the same way everywhere. Configuration comes from `smurf.yaml`, flags and environment variables, never from the CI system.

| CI system | How to run smurf | Where failures show up |
|---|---|---|
| GitHub Actions | `clouddrove/smurf` action | Annotations and job summary |
| GitLab CI | Container image | Log and report file |
| CircleCI | Container image | Log and report file |
| Jenkins | Container image | Log and report file |
| Anything else | Container image or binary | Log and report file |

The image is `ghcr.io/clouddrove/smurf`, for `linux/amd64`. It includes Terraform, Trivy, SOPS, the Docker CLI, the AWS CLI, gcloud with the GKE login plugin, Git, curl and jq. On ARM runners, install the binary instead.

Pin a version, such as `ghcr.io/clouddrove/smurf:v1.5.0`, so that a pipeline does not change on its own.

## Failure report

Set `SMURF_SUMMARY_FILE` to an absolute path, and smurf writes a Markdown report there when a Helm release fails: each unhealthy pod, its state and the reason. The file is created only if there is something to report. On GitHub Actions this goes to the job summary and needs no setup.

## Terraform plan summary

`smurf stf plan` adds a table of what would change to the job summary, with deletions and replacements first. Attribute values are left out, because they can be secrets. In other systems it goes to `SMURF_SUMMARY_FILE`.

This is what a reviewer sees:

> **📝 Terraform plan: 0 to create, 2 to update, 0 to replace, 0 to delete**
>
> Directory: `infra`
>
> | Action | Resource |
> |---|---|
> | update | `terraform_data.database` |
> | update | `terraform_data.network` |
> | update | `output.network` |

With [several directories](stf.md#several-directories), the summary starts with one table that has a row per directory, followed by the changes of each:

> **⚠️ Terraform plan by directory**
>
> | Directory | Create | Update | Replace | Delete | Result |
> |---|---|---|---|---|---|
> | `infra/app` | 1 | 0 | 0 | 0 | changes |
> | `infra/db` | 0 | 0 | 1 | 0 | changes |
> | `infra/net` | 0 | 0 | 0 | 0 | no changes |

To apply exactly the plan that was reviewed, save it and hand the file over:

```bash
smurf stf plan --dir infra --out reviewed.tfplan
smurf stf apply reviewed.tfplan --dir infra
```

A plan file holds secrets in clear text. Store it only where the state is allowed to be.

## Slack alerts

Put the address of a [Slack incoming webhook](https://api.slack.com/messaging/webhooks) into the variable `SMURF_SLACK_WEBHOOK`. Smurf then sends a message when

- `deploy`, or a command of `selm` or `stf` that changes something, fails
- `stf drift` finds drift

```yaml
on:
  schedule: [{cron: "0 6 * * *"}]
jobs:
  drift:
    runs-on: ubuntu-latest
    env:
      SMURF_SLACK_WEBHOOK: ${{ secrets.SLACK_WEBHOOK }}
    steps:
      # check out the code, install smurf and log in to the cloud first
      - run: smurf stf init --dir 'infra/*'
      - run: smurf stf drift --dir 'infra/*' --detailed-exitcode
```

- The message has the command, the environment, the start of the error and a link to the job. Known kinds of secrets are removed from the error. Use a channel for people who may also read the job log.
- `SMURF_SLACK_ON=always` announces successful changes too.
- `deploy --dir` sends one message for all services. A `--dry-run` sends none.
- The address is a secret: anyone who has it can write to the channel. Smurf never prints it.
- When Slack cannot be reached, there is a warning, and the result of the command stays the same.

## Comment on the pull request

`--comment` writes the summary of `stf plan`, `selm diff` or `deploy --dry-run` to the pull request, or the merge request in GitLab. The next run updates that comment, so there is one per plan and per release.

=== "GitHub Actions"

    ```yaml
    on: pull_request
    permissions:
      contents: read
      pull-requests: write
    jobs:
      plan:
        runs-on: ubuntu-latest
        env:
          GITHUB_TOKEN: ${{ github.token }}
        steps:
          - uses: actions/checkout@v7
          - uses: clouddrove/smurf@v1.5.0
          - run: smurf stf init --dir 'infra/*'
          - run: smurf stf plan --dir 'infra/*' --comment
          - run: smurf selm diff web ./chart -n prod --comment
    ```

=== "GitLab CI"

    ```yaml
    plan:
      image:
        name: ghcr.io/clouddrove/smurf:v1.5.0
        entrypoint: [""]
      rules:
        - if: $CI_PIPELINE_SOURCE == "merge_request_event"
      script: # GITLAB_TOKEN is a masked CI/CD variable with a project access token, scope api
        - smurf stf init --dir infra
        - smurf stf plan --dir infra --comment
    ```

- The comment names resources and Kubernetes objects, and the commit. Values stay in the log.
- When the comment cannot be written, for example because a fork has a read-only token, there is a warning and the command still succeeds.
- When a plan of a single directory fails, the comment of the last run stays. Compare its commit.
- Outside a pull request, `--comment` does nothing.

## Run only what changed

In a repository with many Terraform directories or services, `--changed-since` skips the ones that a change does not touch. It works with `stf plan`, `sdkr build` and `deploy`:

```yaml
- uses: actions/checkout@v7
  with:
    fetch-depth: 0 # the comparison needs the history
- run: smurf stf plan --dir 'infra/*' --changed-since "origin/$GITHUB_BASE_REF"
- id: build
  run: smurf sdkr build ghcr.io/acme/api:v1 --context services/api --changed-since "origin/$GITHUB_BASE_REF"
- if: steps.build.outputs.skipped == 'false'
  run: smurf sdkr scan ghcr.io/acme/api:v1 --fail-on high
```

`GITHUB_BASE_REF` is set for pull requests. GitLab has `CI_MERGE_REQUEST_DIFF_BASE_SHA`, and Jenkins `origin/$CHANGE_TARGET`. If the commit cannot be found, the command fails instead of skipping anything.

What counts as changed: [Terraform](stf.md#only-what-changed), [images](sdkr.md#skip-a-build-when-nothing-changed), [deployments](deploy.md#several-services-in-one-repository).

## Pass the plan result to later steps

`smurf stf plan` hands over two values, for one or several directories:

| Name | Value |
|---|---|
| `has_changes` | `true` if anything would change |
| `has_destructions` | `true` if anything would be deleted or replaced |

```yaml
- id: plan
  run: smurf stf plan --dir 'infra/*'
- if: steps.plan.outputs.has_destructions == 'true'
  run: echo "This plan destroys something. Review it first."
```

If the plan fails in any directory, neither value is set. Outside GitHub Actions they go to `SMURF_OUTPUT_FILE`, as described below.

## Pass the pushed image to later steps

Every `smurf sdkr push`, `provision-*` and `smurf deploy` hands over two values:

| Name | Value |
|---|---|
| `digest` | `sha256:...` |
| `image` | `repository@sha256:...`, which always means the image you just pushed |

On GitHub Actions they are step outputs and need no setup. Pushing to GHCR needs `packages: write` under the job's `permissions`:

```yaml
- id: push
  env:
    GITHUB_USERNAME: ${{ github.actor }}
    GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
  run: smurf sdkr provision-ghcr ghcr.io/acme/api:v1 --yes
- run: echo "Pushed ${{ steps.push.outputs.image }}"
```

In other systems, set `SMURF_OUTPUT_FILE` to an absolute path. Smurf appends `name=value` lines there, which GitLab reads as a `dotenv` report and a shell can `source`.

## GitLab CI

```yaml
plan:
  image:
    name: ghcr.io/clouddrove/smurf:v1.5.0
    entrypoint: [""]
  variables:
    SMURF_SUMMARY_FILE: $CI_PROJECT_DIR/smurf-summary.md
  script:
    - smurf stf init --dir infra
    - smurf stf plan --dir infra
  artifacts:
    when: always
    paths: [smurf-summary.md]
```

## CircleCI

```yaml
version: 2.1
jobs:
  plan:
    docker:
      - image: ghcr.io/clouddrove/smurf:v1.5.0
    environment:
      SMURF_SUMMARY_FILE: /tmp/smurf-summary.md
    steps:
      - checkout
      - run: smurf stf init --dir infra
      - run: smurf stf plan --dir infra
      - store_artifacts:
          path: /tmp/smurf-summary.md
workflows:
  main:
    jobs: [plan]
```

## Jenkins

Needs the Docker Pipeline plugin.

```groovy
pipeline {
  agent {
    docker {
      image 'ghcr.io/clouddrove/smurf:v1.5.0'
      args '--entrypoint='
    }
  }
  environment {
    HOME = "${WORKSPACE}"
    SMURF_SUMMARY_FILE = "${WORKSPACE}/smurf-summary.md"
  }
  stages {
    stage('Plan') {
      steps {
        sh 'smurf stf init --dir infra'
        sh 'smurf stf plan --dir infra'
      }
    }
  }
  post {
    always { archiveArtifacts artifacts: 'smurf-summary.md', allowEmptyArchive: true }
  }
}
```

`HOME` is set because Jenkins runs the container as its own user, which has no home directory in the image.

## Stop on destructive changes

This works in any system, because the plan is one JSON document on stdout. It needs `jq`.

```bash
smurf stf plan --dir infra -o json > plan.json
jq -e '.data.summary.delete == 0 and .data.summary.replace == 0' plan.json
```

See [AI agents and automation](ai-agents.md) for the format and exit codes.

## Building images

Ready-made pipelines for ECR, GitLab, GHCR, Docker Hub, ACR and Google: [Push to your registry](registries.md).

`smurf sdkr` talks to a Docker daemon, so the job needs one: `docker:dind` as a service on GitLab, `setup_remote_docker` on CircleCI, or the host socket on Jenkins. Access to the host socket is equivalent to root on that host, so use it only on runners you trust.

Runners that start empty rebuild every layer. Pass `--cache`, or set `sdkr.cache` in `smurf.yaml`, to keep the layers in your registry. This works the same on every CI system:

```bash
smurf sdkr build ghcr.io/myorg/my-app:v1.0.0 --cache ghcr.io/myorg/my-app:buildcache
```

Log in to that registry first. See [Faster builds in CI](sdkr.md#faster-builds-in-ci).
