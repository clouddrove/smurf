# Helm using Smurf 🐳

Use `smurf selm <command>` to run smurf selm commands. Supported commands include:

- **`create`**: Create a new Helm chart in the specified directory.  
- **`install`**: Install a Helm chart into a Kubernetes cluster.  
- **`lint`**: Lint a Helm chart.  
- **`list`**: List all Helm releases.  
- **`provision`**: Combination of `install`, `upgrade`, `lint`, and `template` for Helm.  
- **`repo`**: Add, update, or manage chart repositories.  
- **`rollback`**: Roll back a release to a previous revision.  
- **`status`**: Status of a Helm release.  
- **`template`**: Render chart templates.  
- **`uninstall`**: Uninstall a Helm release.  
- **`upgrade`**: Upgrade a deployed Helm chart.
- **`history`**: Prints historical revisions for a given release.
- **`pull`**: Downloads a chart from a repository
- **`init`**: Create `smurf.yaml` configuration file
- **`plugin`**: Manage plugins (`install`, `list`, `uninstall`), which are add-on tools that extend Helm's core functionality.
- **`debug`**: Debug Helm repository configuration.

## Using Smurf Helm in local environment
To upgrade a helm chart using smurf run the command-
```bash
smurf selm  upgrade smurf ./smurf -n smurf
```
![selm](gif/selm_upgrade.mov)

## Using Smurf Helm in GitHub Actions
Using Smurf Helm in GitHub Actions involves calling the Smurf shared workflow.
To lint, template and deploy helm chart workflow will look like-
```yaml
jobs:
  build-and-push:
    runs-on: ubuntu-latest
    steps:
      - name: Set up smurf
        uses: clouddrove/smurf@v1.1.5
        with:
          version: latest

      - name: Helm lint
        run: |
          smurf selm lint <helm_chart_path>

      - name: Helm template
        run: |
          smurf selm template <release_name> <helm_chart_path>

      - name: Helm deploy
        run: |
          smurf selm upgrade <release_name> --install --atomic -f <helm_chart_path>/values.yaml <helm_chart_path>
```

## Using smurf.yaml configure file for Smurf Helm
Use the smurf.yaml configuration file to perform Smurf Helm both locally and in GitHub Actions.
```bash
smurf selm init
```
This creates the `smurf.yaml` configuration file for Helm.
```yaml
selm:
  releaseName: "Release Name"
  namespace: "default"
  chartName: "Chart Name"
  revision: 0
```

Once complete `smurf.yaml` file then install, upgrade, lint, and template in one workflow will look like-
```yaml
jobs:
  build-and-push:
    runs-on: ubuntu-latest
    steps:
      - name: Set up smurf
        uses: clouddrove/smurf@v1.1.5
        with:
          version: latest

      - name: Helm lint
        run: |
          smurf selm provision
```

![selm](gif/selm.mov)

## JSON output for scripts and AI agents

`selm upgrade` and `smurf deploy` accept `-o json`. Stdout then holds exactly one JSON document and every log line goes to stderr. Exit codes do not change.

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
