---
description: Deploy Helm charts with Smurf. Review a diff first, fail when pods are not ready, see the reason, and roll back. Works with Helm 3 and Helm 4 releases.
---

# Helm (selm)

The `selm` subcommand group wraps Helm operations for chart management, deployment, and release lifecycle in Kubernetes clusters.

## Synopsis

```bash
smurf selm <command> [flags] [args]
```

## Commands

| Command | Description |
|---------|-------------|
| `create` | Create a new Helm chart |
| `install` | Install a chart into a cluster |
| `upgrade` | Upgrade (or install) a release |
| `diff` | Show what an upgrade would change |
| `uninstall` | Remove a release |
| `rollback` | Roll back to a previous revision |
| `status` | Show release status |
| `list` | List all releases |
| `history` | Show revision history for a release |
| `lint` | Lint a chart |
| `template` | Render chart templates locally |
| `test` | Run the tests of a deployed release |
| `pull` | Download a chart from a repository |
| `provision` | Run install → upgrade → lint → template |
| `repo add` | Add a chart repository |
| `repo update` | Update chart repositories |
| `repo debug` | Show debug information about Helm repository configuration |
| `plugin install` | Install a Helm plugin |
| `plugin list` | List installed plugins |
| `plugin uninstall` | Remove a Helm plugin |
| `init` | Generate Helm-focused `smurf.yaml` |

## install

Install a Helm chart into a Kubernetes cluster.

```bash
smurf selm install [RELEASE] [CHART] [flags]
```

**Common flags:**

| Flag | Description |
|------|-------------|
| `-n, --namespace` | Target namespace |
| `-f, --values` | Values file(s) |
| `--set` | Set values on the command line |
| `--atomic` | Remove the release again when it fails or its pods are not healthy |
| `--timeout` | Operation timeout in seconds |
| `--debug` | Enable debug output |

```bash
smurf selm install my-release ./charts/my-app -n production -f values.yaml
```

## upgrade

Upgrade an existing release or install if not present.

```bash
smurf selm upgrade [RELEASE] [CHART] [flags]
```

**Common flags:**

| Flag | Description |
|------|-------------|
| `--install` | Install if release does not exist |
| `--atomic` | Roll back to the last revision that worked when the upgrade fails or its pods are not healthy |
| `--wait` | Wait for resources to be ready |
| `--force` | Force resource updates |
| `--history-max` | Maximum revision history to retain |
| `-n, --namespace` | Target namespace |
| `-f, --values` | Values file(s) |
| `--set` | Set values on the command line |
| `--timeout` | Operation timeout in seconds |
| `--debug` | Enable debug output |

```bash
smurf selm upgrade my-release ./charts/my-app -n production --install --atomic --wait
```

![The release is deployed and its pod is running](img/upgrade.svg){ .term }

After an upgrade, Smurf waits until the pods are ready or `--timeout` runs out. If a pod does not start, the command fails and names the pod, the image and the reason:

![The upgrade fails and names the pod and the missing image](img/failed.svg){ .term }

New pods have to stay ready for five seconds, because a container that crashes at once can look ready for a moment. Pods that an upgrade did not touch are not waited for, so an upgrade without changes takes about a second.

An application that restarts while its database starts is given time. After three restarts, the command fails without waiting for the rest of `--timeout`.

A slow application may need a longer `--timeout`. `--skip-verify` turns the check off.

When two pipelines deploy the same release, the second upgrade waits for the first instead of failing. If a deploy was killed halfway, the next one says so and names the command that repairs the release.

!!! warning "An upgrade without values repeats the last ones"
    If you pass no `--values` and no `--set`, Helm reuses the values of the previous release. After a failed `--set image.tag=v9`, a plain upgrade deploys `v9` again. Pass the values you want on every upgrade, or run `smurf selm diff` first to see the result.

## Chart dependencies

When `Chart.yaml` names dependencies that are not in the `charts` directory, as in a fresh checkout, `install`, `upgrade`, `diff`, `template` and `smurf deploy` download them there. No `helm` binary and no `helm repo add` is needed.

- With a `Chart.lock`, exactly those versions are used. Commit that file: without it, smurf takes the newest version that fits and writes the file.
- For a private repository, add it with a login first: `smurf selm repo add`.
- The MCP server only reads, so there a missing dependency is an error.

## Encrypted values

Keep secrets in Git, encrypted with [SOPS](https://getsops.io). Smurf sees that a values file is encrypted and decrypts it in memory, for `install`, `upgrade`, `diff`, `template`, `lint` and `smurf deploy`:

```bash
sops encrypt --in-place secrets.yaml
smurf selm upgrade web ./chart -n prod -f values.yaml -f secrets.yaml
```

For `smurf deploy`, name the file in `smurf.yaml`:

```yaml
selm:
  fileName: values.yaml
  valuesFiles: [secrets.yaml]
```

- The `sops` program has to be installed. The Docker image of smurf has it.
- SOPS finds the key as usual: `SOPS_AGE_KEY`, or the credentials for AWS KMS, Azure Key Vault or Google KMS.
- `diff` masks what a chart puts in a Secret. If your chart puts a secret into something else, such as a variable of a Deployment, it is visible in `diff`, in `template` and in the cluster.
- The MCP server does not decrypt, so an AI agent cannot read these values.

## Kustomize patches

When a chart has no value for what you need, or is not yours, change its output with a [Kustomize component](https://kubectl.docs.kubernetes.io/guides/config_management/components/):

```yaml title="patches/kustomization.yaml"
apiVersion: kustomize.config.k8s.io/v1alpha1
kind: Component
patches:
  - target: {kind: Deployment, name: web}
    patch: |
      - {op: add, path: /spec/template/spec/priorityClassName, value: high}
```

```bash
smurf selm diff web ./chart -n prod --kustomize patches
smurf selm upgrade web ./chart -n prod --kustomize patches
```

- `install`, `upgrade`, `diff` and `template` take `--kustomize`. For `smurf deploy`, set `selm.kustomize` in `smurf.yaml`. An [environment](configuration.md#environments) can have its own.
- The result is still a Helm release, with its history and rollback. Nothing else has to be installed.
- `kind` must be `Component`, not `Kustomization`. Helm hooks are not patched, as with Helm 3.
- Pass `--kustomize` on every upgrade. One without it removes the patches.

## Custom resource definitions

A chart can bring its own kinds of objects in a `crds` directory, as cert-manager or Argo CD do. Helm creates them on the first install and never updates them, because the whole cluster shares them. Kubernetes then drops the fields it does not know, and the upgrade still succeeds.

`install`, `upgrade` and `diff` therefore warn when the chart has other definitions than the cluster. To update them:

```bash
smurf selm diff my-release ./chart -n prod --update-crds      # shows the change
smurf selm upgrade my-release ./chart -n prod --update-crds
```

- For `smurf deploy`, set `selm.updateCRDs: true` in `smurf.yaml`.
- The definitions are updated before the rest. Objects of those kinds are then sent in full, so a field that was dropped earlier comes back.
- Smurf never deletes a definition, because that deletes every object of its kind. A rollback does not restore an older one.
- Another release may use the same definitions. Look at the diff first, and update them in one place only.
- The account needs permission to update `customresourcedefinitions`. To compare, reading them is enough.

## diff

Show what an upgrade would change, without changing it. Pass the same chart and values as for the upgrade.

```bash
smurf selm diff [RELEASE] [CHART] [flags]
```

![A diff of a Deployment where replicas goes from 1 to 3](img/diff.svg){ .term }

A changed Secret shows which key differs, never its value:

```console
$ smurf selm diff my-app ./charts/my-app -n production --set db.password=new
Secret/my-app-db (namespace production) will be changed
@@ -5,4 +5,4 @@
 metadata:
   name: my-app-db
 stringData:
-  password: REDACTED (value 1)
+  password: REDACTED (value 2)

INFO: 0 to add, 1 to change, 0 to remove
```

The number only tells you that the value differs. In other objects, credentials are masked when their name or format gives them away.

| Flag | Description |
|------|-------------|
| `-n, --namespace` | Namespace of the release |
| `-f, --values` | Values file(s) |
| `--set`, `--set-literal` | Set values on the command line |
| `--repo-url`, `--version` | Chart repository and version |
| `--detailed-exitcode` | Exit with 0 for no changes, 2 for changes and 1 for an error |
| `-o json` | Print one JSON document |

In CI, the changed objects are also listed in the job summary, removals first.

`smurf selm install --dry-run` and `smurf selm upgrade --dry-run` show the same.

Good to know:

- A release that does not exist shows every object as added.
- The comparison is with the manifest Helm stored. A change made with `kubectl` does not appear.
- Helm hooks are not compared, so "no changes" does not cover them.
- [Custom resource definitions](#custom-resource-definitions) that differ are a warning, and `outdated_crds` in the JSON output.
- A chart that generates random values, such as a password, shows a change every time.
- An object with the annotation `helm.sh/resource-policy: keep` is listed as removed, but Helm leaves it in the cluster.

## provision

Lint the chart, then install the release or upgrade it if it exists. A chart with a lint error is not deployed.

```bash
smurf selm provision [RELEASE] [CHART] [flags]
```

```bash
smurf selm provision my-release ./charts/my-app -n production
smurf selm provision   # reads from smurf.yaml
```

## list and status

```bash
smurf selm list -n production
smurf selm status my-app -n production
```

![A table of releases with their revision, status and chart](img/list.svg){ .term }

`list`, `status` and `history` accept `-o json`.

## lint

Validate a chart against best practices.

```bash
smurf selm lint <CHART_PATH>
```

Exits with code 1 when the chart has an error. Notes and warnings do not fail it.

![Lint output with one note and a success message](img/lint.svg){ .term }

## template

Render chart templates locally without installing.

```bash
smurf selm template [RELEASE] [CHART] [flags]
```

The output is plain YAML, so you can save it or compare it:

```bash
smurf selm template my-app ./charts/my-app -f values.yaml > rendered.yaml
```

## test

Run the tests that a chart brings, after a deploy. A test is an object with the annotation `helm.sh/hook: test`, usually a pod that calls the application:

```yaml title="templates/tests/answers.yaml"
apiVersion: v1
kind: Pod
metadata:
  name: "{{ .Release.Name }}-answers"
  annotations: {"helm.sh/hook": test}
spec:
  restartPolicy: Never
  containers:
    - {name: check, image: "busybox:1.37", command: [wget, -qO-, "http://{{ .Release.Name }}"]}
```

```bash
smurf selm test my-release -n production
```

The log of each test is printed, and the command fails when a test does. `-o json` lists the tests with their status. A chart without tests gives a warning.

## rollback

Roll back a release to a previous revision.

```bash
smurf selm rollback <RELEASE> [REVISION] [flags]
```

```bash
smurf selm rollback my-app 3 -n production
```

![Rollback output with the new revision number](img/rollback.svg){ .term }

## uninstall

Remove a release and the objects it installed.

```bash
smurf selm uninstall my-app -n production
```

Objects with the annotation `helm.sh/resource-policy: keep` stay in the cluster. A release that does not exist is an error. In a cleanup job, add `--ignore-not-found`.

## history

Show revision history for a release.

```bash
smurf selm history <RELEASE> [flags]
```

![A table of revisions with their date, status and chart](img/history.svg){ .term }

Use `--history-max` on upgrade to control how many revisions are retained.

## pull

Download a chart from a remote repository.

```bash
smurf selm pull <CHART> [flags]
```

Supports OCI registries and traditional Helm repositories.

## repo

Manage Helm chart repositories.

```bash
smurf selm repo add <NAME> <URL>
smurf selm repo update
smurf selm repo debug
```

## plugin

Manage Helm plugins.

```bash
smurf selm plugin install <PATH_OR_URL>
smurf selm plugin list
smurf selm plugin uninstall <PLUGIN>
```

## Helm 3 and Helm 4

Smurf is built on the Helm 4 SDK. You do not need the `helm` command installed, and you do not need to migrate anything:

- Releases created by Helm 3 can be listed, upgraded, rolled back and uninstalled with Smurf.
- Releases created by Smurf can still be managed with the Helm 3 command.
- Charts with `apiVersion: v2` work unchanged.

Three choices keep existing pipelines behaving as they did:

| Behaviour | What Smurf does |
|---|---|
| Applying changes | New releases use client-side apply, as Helm 3 does. An upgrade keeps the method the release already uses. |
| Waiting | Smurf polls for readiness, so a CI account needs no extra `watch` permission. |
| `--force` | Replaces the resources, using client-side apply, because Helm does not allow force with server-side apply. |

## Choosing the cluster

Smurf uses the current context of your kubeconfig. To pick another one, set `KUBECONTEXT` or `HELM_KUBECONTEXT`:

```bash
KUBECONTEXT=staging smurf selm status my-app -n production
```

## Using smurf.yaml

Generate a Helm config:

```bash
smurf selm init
```

```yaml
selm:
  releaseName: "my-app"
  namespace: "production"
  chartName: "./charts/my-app"
  revision: 0
```

Then run commands without positional arguments:

```bash
smurf selm upgrade --install --atomic
smurf selm provision
```

## GitHub Actions example

```yaml
jobs:
  helm-deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7

      - name: Setup Smurf
        uses: clouddrove/smurf@v1.5.0
        with:
          version: v1.5.0

      - name: Lint chart
        run: smurf selm lint ./charts/my-app

      - name: Render templates
        run: smurf selm template my-app ./charts/my-app

      - name: Deploy
        run: |
          smurf selm upgrade my-app ./charts/my-app \
            --install --atomic --wait \
            -n production \
            -f ./charts/my-app/values.yaml
```

See [Configuration](configuration.md) for the full `smurf.yaml` reference.
