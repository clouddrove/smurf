---
description: What is new, changed and fixed in each release of Smurf.
---

# Changelog

All notable changes to Smurf are documented here. For the full commit history, see the [GitHub repository](https://github.com/clouddrove/smurf).

## v1.5.0 (2026-12-31)

Tested with a local Kubernetes cluster, a local registry, GHCR, Terraform and OpenTofu. Pushes to Amazon ECR, Azure and Google registries have unit tests, but this version has not been run against real accounts there yet. Try it in a test environment first, and [report](https://github.com/clouddrove/smurf/issues) what fails.

### Added

- `--changed-since` for `stf plan`, `sdkr build` and `deploy` skips what does not differ from a Git branch, tag or commit. Terraform directories also count as changed when a local module or file they use did
- `sdkr cleanup` removes old images from ECR, GHCR, ACR and other registries, and keeps those that a Kubernetes cluster uses. It only lists them until you add `--delete`
- `selm diff` shows what an upgrade would change, with Secret values masked. AI agents can use it through the read-only MCP tool `helm_diff`
- `--cache`, or `sdkr.cache` in `smurf.yaml`, keeps the build cache in a registry, so a fresh CI runner reuses layers
- `environments:` in `smurf.yaml` with `--env` or `SMURF_ENV`, for Docker, Helm and Terraform
- An `stf:` section in `smurf.yaml` for the directory, variable files and variables
- `smurf deploy` and the build commands read `context`, `dockerfile`, `target`, `platform` and `buildArgs` from `smurf.yaml`, and deploy also reads `selm.atomic`
- `selm install`, `upgrade` and `diff` warn when the CRDs of a chart differ from the cluster, which Helm never updates. `--update-crds`, or `updateCRDs: true` in `smurf.yaml`, updates them
- `selm test` runs the tests of a deployed release, as `helm test` does, prints their logs and fails when one does
- `selm.imageDigest: true` makes `smurf deploy` run exactly the image that it pushed, by digest
- `stf plan --changed-since` warns about deleted directories, because what they created may still run
- Push to any registry, such as GitLab or Harbor, with the login that `docker login` saved: `sdkr push registry`, `sdkr provision-registry`, and `registry: true` for `smurf deploy`
- `selm install`, `upgrade`, `diff` and `template` have `--kustomize`, and `smurf deploy` has `selm.kustomize`, to patch a chart that is not yours
- Slack alerts for failed changes and for drift: set `SMURF_SLACK_WEBHOOK`
- Values files that are encrypted with SOPS are decrypted in memory, in all `selm` commands and in `smurf deploy`
- `selm.valuesFiles` in `smurf.yaml` lists more values files for `smurf deploy`, such as one with secrets
- All `stf` commands work with OpenTofu: set `stf.tool: tofu` in `smurf.yaml` or `SMURF_STF_TOOL=tofu`. Where only OpenTofu is installed, nothing has to be set
- `stf drift --detailed-exitcode` exits with 2 when there is drift, and drift of a single directory is in the job summary too
- `--lock-timeout` for the `stf` commands waits for a state lock that another pipeline holds
- `smurf deploy --dry-run` shows what a deploy would change in the cluster, without building anything. With `--comment` the changes of every service are in the pull request
- `selm install` and `selm upgrade` have `--dry-run`, which shows what would change like `selm diff`
- `--comment` for `stf plan` and `selm diff` shows the changes in the pull request on GitHub or the merge request on GitLab, and updates that comment on the next run
- `smurf deploy --dir 'services/*'` deploys several services, each with its own `smurf.yaml`, and `--parallel` runs some at the same time
- `dependsOn` in the `smurf.yaml` of a service sets the order of `smurf deploy --dir`, with `--parallel` too. When a service fails, those that need it are skipped
- `stf init`, `stf apply` and `stf destroy` accept several directories. `stf.dependsOn` in `smurf.yaml` sets the order, and `destroy` reverses it. When one fails, those that depend on it are skipped
- `stf plan --dir 'infra/*' --out tfplan` saves one plan in each directory, and `stf apply --dir 'infra/*' --plan tfplan` applies exactly those
- `stf plan` and `stf drift` run several directories at once, for example `--dir 'infra/*'`
- `stf plan` sets the step outputs `has_changes` and `has_destructions`
- For AI tools, every documentation page is also published as Markdown, and `llms-full.txt` holds all guides in one file

### Changed

- `selm upgrade` and `smurf deploy` finish sooner: pods are checked every second instead of every five, and pods that the upgrade did not touch are not waited for
- Two upgrades of one release at the same time no longer fail with "release: already exists" or "another operation is in progress". The second one waits. After a deploy that was killed, the error names the command that repairs the release
- The Docker image is a third smaller to download, 234 MB instead of 340, although SOPS is new in it, and the smurf binary about half. `gsutil` and `bq`, which smurf never used, are not in the image any more. Use `gcloud storage` instead of `gsutil`
- `sdkr.dockerfile` in `smurf.yaml` is used now. It was ignored before, so check that the path is right: it is relative to the build context
- Logs no longer hold the leftovers of a spinner, and `selm lint` prints an error once
- The first line of an error is red, and `selm diff` shows colors in the log of a CI system
- `selm provision` lints the chart first and stops on an error. It used to lint while it was deploying, and ignored the result. It no longer prints the rendered chart, which can hold secrets
- `sdkr build`, `tag`, `remove` and `push az` and `stf init` say each thing once, errors included
- `selm status` shows one table of resources and one of pods. `selm install` and `selm upgrade` show the same
- When a Helm release fails, each failing pod is shown once, with the cause, the exit code and the logs. Pods with the same problem are grouped
- Amazon ECR uses version 2 of the AWS library, because version 1 no longer gets security fixes. Logins from `~/.aws/config`, such as single sign-on, work now
- When dependencies from `Chart.yaml` are missing in `charts/`, `selm install`, `upgrade`, `diff`, `template` and `deploy` download them, in the versions from `Chart.lock` if it exists. They were silently left out of the release before
- `selm template` prints hooks too, as Helm does
- `selm repo update` with an unknown name, and `stf state-push` without a confirmation, are errors
- `--ai` prints to stderr, and so do the messages of `stf graph`, so stdout holds only the result
- When a variable in `sdkr.imageName` or `selm.namespace` is not set, the command that uses it fails. It used `latest` or `default` before
- `sdkr.targetImageTag: v1.0.0` tags the source repository. It was taken for an image name before
- Removed `stf import --allow-missing`, which Terraform no longer supports and which always failed
- `selm uninstall` fails when the release does not exist or its objects do not go away. Add `--ignore-not-found` where a missing release is fine
- Images are built with BuildKit when buildx is installed. Use `--buildkit=false` for the classic builder
- `stf plan` and `stf drift` reject extra arguments together with `--dir`
- Terraform logs show the names of variables, not their values
- `sdkr push hub` and `deploy` with `dockerHub: true` refuse images on GHCR, ACR, ECR and Google registries, because those would receive your Docker Hub credentials
- `sdkr push az` pushes the local image with exactly the name you give
- The Docker image passes three or more arguments on unchanged, so options packed into one of them, such as `sdkr build "app:v1 --no-cache"`, must be separate arguments
- `stf init --migrate-state` needs `--force-copy` when there is no terminal, and cannot be combined with `--reconfigure`
- `stf state-rm` stops when it cannot save a backup. Use `--backup=false` to go on without one

### Fixed

- `--atomic` and `selm.atomic` also roll back when the pods start and then crash. The command failed before, but the broken version stayed deployed. A first installation is removed again
- `sdkr build --buildkit=false` accepts platforms with a variant, such as `linux/arm/v7`, and packs the build context once instead of twice
- **Security:** `stf output` and `stf provision` printed the real values of sensitive outputs, also in CI logs. Every earlier release does this. If you ran one of them in CI with sensitive outputs, change those secrets
- **Security:** `--debug` on `selm install` and `selm upgrade` printed the values of `--set` and `--set-literal`. It prints only their names
- `selm upgrade --install` installs a release although a Deployment that does not belong to Helm carries its label. It failed with "release not found"
- **Important:** `selm upgrade` could not change a field of a release made with the `helm` 4 command, because of a conflict with its owner
- **Important:** `selm provision` ignored the values file of the chosen environment. It has a `--values` option now
- **Important:** errors in JSON output and MCP results no longer quote lines from your files, which could hold credentials
- **Important:** with `KUBECONTEXT` or `HELM_KUBECONTEXT` set, some steps of `selm` used the current context of the kubeconfig instead. `selm uninstall` could delete objects in the wrong cluster
- **Important:** `selm uninstall` deleted every Deployment and Service with the label of the release, also those of other tools and those marked `helm.sh/resource-policy: keep`. Only the objects of the release are removed now
- **Important:** `selm rollback` and `selm uninstall` looked for objects without a namespace in `default` instead of the namespace of the release
- **Important:** `selm install`, `selm upgrade` and `selm diff` with an `oci://` chart could load a different chart from Helm's cache. Only the requested chart is loaded now, and a failed pull is an error
- **Important:** `deploy` with ECR could push an older local image instead of the one it had just built
- **Important:** ECR pushes went to the account of the AWS credentials, even when the image name had another one. They stop now
- **Important:** `stf init --migrate-state` and `--force-copy` did not migrate the state
- **Important:** `stf show` printed sensitive values. They are hidden now, except with `--json`
- `selm upgrade` waits until a StatefulSet or DaemonSet runs the new version, and no longer fails because of pods from before the upgrade
- A pod that crashes once or twice while it starts, or waits for a Secret, no longer fails an install at once
- Passwords in the messages of pods are hidden in JSON output and from AI tools
- `chartName: charts/app` works on the first deploy, without `./` in front
- `selm repo add` stores a changed login, `selm pull` honors `--devel` and `--prov`, and `selm create` accepts a path
- `selm plugin install --verify=false` installs plugins from Git repositories with Helm 4
- `selm status` no longer crashes when a pod of the chart waits for a node
- `selm install` and `selm upgrade` no longer call a release healthy when its pods crash right after they start. The pods have to stay ready for five seconds
- `selm status` also checks StatefulSets, DaemonSets, Jobs and every pod of the release. Before, a database that never started counted as ready
- Pushing to Google registries works with the login of the machine on Google Cloud, such as in Cloud Build or GKE
- The GitHub Action works on Windows and in containers without sudo, and leaves the files of your checkout alone
- `sdkr push` and `provision-*` use credentials from `smurf.yaml` when the image is an argument
- `sdkr scan` shows why trivy failed in every output format, and `stf validate` shows errors that have only a summary
- `--ai` shows the details of each step, and explains `stf validate` failures
- More formats of credentials are hidden, such as GitLab, npm, Slack and Vault tokens
- `selm` commands read the namespace from `smurf.yaml` when you leave out the release and chart, and an explicit `-n default` is respected
- `selm install` and `selm upgrade` find the pods of charts without the label `app.kubernetes.io/instance`, wait for finished Jobs correctly, and fail when a quota blocks the new pods
- `selm plugin install` fails when a plugin could not be installed, and `selm list -o json` prints `[]` when there are no releases
- `oci://` charts no longer need the `helm` program
- A failed image build reports the reason instead of the exit status
- With BuildKit, the build timeout, labels and a Dockerfile inside `--context` work
- A failed plan no longer repeats variable values in its JSON error
- `stf output` prints lists and maps correctly
- The Docker image printed all arguments, including secrets, and split values that contain spaces
- `deploy` changes only the top-level `image` in the values file, and prefers the `values.yaml` inside the chart
- `deploy --timeout` covers ECR and Google registries, and `deploy` warns when several registries are enabled
- `sdkr push` with an unknown target, `sdkr scan` with an empty `--fail-on` and an unknown `DOCKER_CONTEXT` are errors
- `sdkr push gcp` expands short names, and `--delete` removes the image that was pushed
- `sdkr provision-gcp` works without an image argument or `--context`
- `stf state-rm` and `stf fmt` exit 1 when something failed, and `stf fmt` skips hidden directories such as `.terraform`
- `stf state-pull`, `state-push` and `state-rm` use the `terraform` in your `PATH` and your environment, and `state-pull > file` holds only the state
- `--lock=false` works for `stf refresh`, `apply` and `destroy`, and `stf refresh` works with an empty state
- `stf init --from-module` keeps the backend options

## v1.4.1 (2026-12-31)

### Security

These commands printed secrets, also in CI logs. If you ran one of them with secrets, change those secrets:

- `stf output` and `stf provision` printed the values of sensitive outputs
- `stf show` printed the values of sensitive outputs and attributes
- `selm provision` printed the rendered chart with its Secrets
- `selm install` and `selm upgrade` with `--debug` printed the values of `--set` and `--set-literal`
- `selm install` and `selm upgrade` quoted part of a `--set` value that contains a comma in the error

## v1.4.0 (2026-12-30)

Two checks are stricter, so a pipeline that passed by mistake can now fail: `selm upgrade` waits for its pods, and `selm lint` fails on a broken chart.

### Added

- `smurf mcp`, a read-only server that lets AI agents inspect Terraform, Helm and images
- `-o json` for `stf plan`, `stf drift`, `selm upgrade` and `deploy`
- Failure reports for any CI system through `SMURF_SUMMARY_FILE`
- `sdkr scan --fail-on high` stops a pipeline on vulnerabilities, and `-o sarif` writes a report for GitHub code scanning
- Every push reports the image digest to later CI steps
- `stf plan` adds a table of changes to the CI job summary

### Changed

- Smurf uses Helm 4. Releases made by Helm 3 keep working, and nothing needs to be migrated

### Fixed

- `sdkr build` follows `.dockerignore`, so files such as `.env` stay out of images
- Credentials are masked in GitHub job summaries and annotations
- `selm provision` no longer upgrades a release twice
- `deploy` passes the values file named in `selm.fileName` to Helm
- `selm upgrade` reports success only after the pods are ready
- `selm template` and `selm lint` let the last values file win, as `selm upgrade` does
- `selm template` prints plain YAML that can be piped to `kubectl`
- `selm repo` commands follow `HELM_REPOSITORY_CONFIG`, and the repository list is readable only by its owner
- `stf apply` and `stf destroy` no longer leave a `plan.out` file behind. Older versions may have left one in your Terraform directories. It can hold secrets, so delete it
- `stf apply` applies changes that only affect outputs
- Variable files and saved plans work with `--dir`
- `stf show --json` prints valid JSON
- `selm lint` fails when the chart has errors. It used to print them and succeed
- `deploy` handles image names of registries with a port, such as `localhost:5000/app:v1`

## v1.3.0 (2026-12-11)

- The Homebrew formula is updated by the release workflow
- Dependency and security updates

## v1.2.1 (2026-09-08)

- `stf fmt` accepts `--dir`, and `stf format` works as an alias

## v1.2.0 (2026-09-07)

### Added

- `--ai` works with any OpenAI-compatible provider, with caching and cost limits
- Helm failures appear in the GitHub Actions summary and annotations

### Fixed

- An upgrade fails when its pods cannot start
- Unknown subcommands fail instead of exiting 0
- `sdkr` works with Docker Desktop contexts

## v1.1.9 (2026-07-17)

Maintenance release.

## v1.1.2 — 2026-04-30

### Bug fixes

- Updated Go version from 1.25.5 to 1.25.8
- Replaced ANSI escape sequences with `pterm` for safe, consistent `show` command output

## v1.0.0 — 2026-01-20

### Added

- New Terraform state management commands:
  - `smurf stf state-rm`
  - `smurf stf state-pull`
  - `smurf stf state-push`
  - `smurf stf import`

### Fixed

- Updated `deploy` command
- Updated `smurf selm install` command
- Improved Kubernetes error handling

## v0.1.3 — 2026-01-20

### Added

- Timeout support for `smurf stf fmt`

## v0.1.2 — 2026-01-20

### Added

- Multi-threading support for `smurf selm upgrade`

### Fixed

- OCI chart loading in GitHub Actions

## v0.1.0 — 2025-12-15

### Added

- GCP support for `smurf sdkr`
- `--history-max` flag for `smurf selm`

### Fixed

- Updated Terraform provision command
- Updated `smurf stf plan --out` flag

## v0.0.9 — 2025-11-26

### Added

- GitHub Container Registry (GHCR) support
- `smurf deploy` command
- `smurf selm init` command

### Fixed

- Updated `smurf stf fmt` command
- Improved GHCR provision logging

## v0.0.8 — 2025-11-11

### Added

- Full Terraform command suite (`smurf stf`)

## v0.0.7 — 2025-11-04

### Added

- `smurf.yaml` configuration file
- GHCR push commands
- Helm init and management features

## v0.0.6 — 2025-10-03

### Changed

- Refactored `smurf selm` commands for better logging and error handling

### Fixed

- `selm template` issue ([#268](https://github.com/clouddrove/smurf/issues/268))

## v0.0.5 — 2025-09-23

### Fixed

- `smurf selm template` timeout issue
- `selm upgrade` readiness handling

## v0.0.4 — 2025-09-01

### Added

- `--wait` flag for `smurf selm upgrade`

## v0.0.3 — 2025-08-26

### Added

- Enhanced logging for `sdkr` and `selm`
- `install.sh` script

### Fixed

- Chart repository support in upgrade command

## v0.0.2 — 2025-08-21

### Added

- Enhanced logging structure
- Installation script

## v0.0.1 — 2025-08-20

### Added

- Initial release of Smurf CLI
- Docker (`sdkr`) and Helm (`selm`) command wrappers
- Registry support: ACR, Docker Hub, AWS ECR, GCP

---

[View all releases on GitHub →](https://github.com/clouddrove/smurf/releases)
