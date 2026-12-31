# Smurf: one CLI for Docker, Helm, Kubernetes and Terraform

AI-assisted DevOps CLI that wraps Docker, Helm and Terraform behind one interface,
with error diagnosis that runs free and offline against a local model, or against
any OpenAI-compatible provider with your own key.

![Banner](https://github.com/clouddrove/terraform-module-template/assets/119565952/67a8a1af-2eb7-40b7-ae07-c94cde9ce062)

<p align="center">
    <a href="https://goreportcard.com/report/github.com/clouddrove/smurf">
        <img alt="Go Report Status" src="https://goreportcard.com/badge/github.com/clouddrove/smurf">
    </a>
    <a href="https://github.com/clouddrove/smurf/actions/workflows/build.yml">
        <img alt="Build Status" src="https://github.com/clouddrove/smurf/actions/workflows/build.yml/badge.svg">
    </a>
    <a href="https://www.launchpass.com/devops-talks">
        <img alt="Slack Chat" src="https://img.shields.io/badge/join%20slack-blue">
    </a>
  <a href="http://www.apache.org/licenses/LICENSE-2.0">
    <img alt="Apache-2.0 License" src="https://img.shields.io/badge/apache-2-0.svg">
  </a>
</p>


<p align="center">
<a href='https://facebook.com/sharer/sharer.php?u=https://github.com/clouddrove/smurf'>
  <img title="Share on Facebook" src="https://user-images.githubusercontent.com/50652676/62817743-4f64cb80-bb59-11e9-90c7-b057252ded50.png" />
</a>
<a href='https://www.linkedin.com/shareArticle?mini=true&title=smurf&url=https://github.com/clouddrove/smurf'>
  <img title="Share on LinkedIn" src="https://user-images.githubusercontent.com/50652676/62817742-4e339e80-bb59-11e9-87b9-a1f68cae1049.png" />
</a>
<a href='https://twitter.com/intent/tweet/?text=smurf&url=https://github.com/clouddrove/smurf'>
  <img title="Share on Twitter" src="https://user-images.githubusercontent.com/50652676/62817740-4c69db00-bb59-11e9-8a79-3580fbbf6d5c.png" />
</a>
</p>

<p align="center">
Smurf is a Go CLI that wraps Docker, Helm, Kubernetes and Terraform behind one consistent interface, using the Go SDKs of Docker and Helm and your installed Terraform. One binary, one config file, unified commands: build and push images to any major registry, install and upgrade Helm releases, plan and apply Terraform, or chain the whole pipeline with a single <code>smurf deploy</code>. When something fails, <code>--ai</code> explains why in plain terms, and in GitHub Actions the cause is published to the job summary rather than buried in the log. Less context switching, fewer one-off scripts, the same commands locally and in CI.
</p>

<p align="center">
  <img alt="smurf building and pushing an image to ECR" src="docs/sm/docs/gif/smurf-demo.gif" width="800" />
</p>

## Installation ⚙️

### Homebrew (macOS and Linux)
```bash
brew tap clouddrove/homebrew-tap
brew install smurf
```

### Install script (Linux and macOS)
Downloads the release archive for your OS/arch and verifies it against `checksums.txt`:
```bash
curl -fsSL https://raw.githubusercontent.com/clouddrove/smurf/master/install/install.sh | bash
```

### Docker
The image bundles smurf together with docker-cli, aws-cli, gcloud, terraform, and trivy:
```bash
docker run --rm ghcr.io/clouddrove/smurf:latest version
```

### Go
```bash
go install github.com/clouddrove/smurf@latest
```

### Manual download
Grab the archive for your platform from the [releases page](https://github.com/clouddrove/smurf/releases), verify it against `checksums.txt`, and put the binary on your `PATH`.

### GitHub Actions
```yaml
    - name: Setup Smurf
      uses: clouddrove/smurf@v1.5.0
```

### Azure DevOps
Smurf is available as an [Azure DevOps Marketplace extension](https://marketplace.visualstudio.com/items?itemName=clouddrove.smurf-azure-pipelines). Extension source and release notes live in [azure-devops-extension](azure-devops-extension/README.md).

```yaml
steps:
  - task: Smurf@1
    displayName: Setup Smurf
    inputs:
      version: latest
      command: ""

  - script: smurf stf plan
    displayName: Terraform plan
```

You can also run a single Smurf command directly through the task:

```yaml
steps:
  - task: Smurf@1
    inputs:
      version: latest
      command: stf plan
```

### From source
See the [installation guide](docs/sm/docs/installation.md) for building from source and platform notes.

## Quickstart 🏁

New here? [Deploy your first app](https://smurf.clouddrove.com/tutorial/) builds an
image, deploys it to a local cluster, breaks it and rolls it back. The full
documentation is at [smurf.clouddrove.com](https://smurf.clouddrove.com).

```bash
# Write a starter smurf.yaml with both sdkr and selm sections (0600, refuses to overwrite)
smurf init

# Build the Docker image described in smurf.yaml
smurf sdkr build

# Build, push, and (if selm.deployHelm is true) install/upgrade the Helm release, all from smurf.yaml
smurf deploy
```

## Shell completion 🐚

`smurf completion <bash|zsh|fish|powershell>` generates a completion script for your shell (`smurf completion --help` for the full list and per-shell install instructions). Where it makes sense, completion is dynamic: Helm release-name arguments (`selm upgrade/uninstall/status/history/rollback`), `--namespace`/`-n` flags, and `stf state-rm` resource addresses complete against your current cluster/state instead of just showing static hints. If the cluster or backend isn't reachable, these simply produce no suggestions rather than erroring.

```bash
# zsh, current session
source <(smurf completion zsh)

# bash, current session
source <(smurf completion bash)
```

See the [installation guide](docs/sm/docs/installation.md#shell-completion) for persisting completion across shell sessions on bash/zsh/fish/PowerShell.

## Features 🚀

### 🐳 Docker Command Wrapper (`sdkr`)
Streamline Docker image workflows:
- `build`, `scan`, `tag`, `push`, `remove`, `cleanup`, `init`
- `scan --fail-on high` stops a pipeline on vulnerabilities, and on images whose OS is end of life; `-o sarif` feeds GitHub code scanning
- `cleanup` removes old images from a registry and [keeps those your cluster uses](docs/sm/docs/sdkr.md#cleanup). It lists them first, and deletes only with `--delete`
- Pushes to ECR, ACR, Google, GHCR, Docker Hub, and with your `docker login` to [any other registry](docs/sm/docs/sdkr.md#push), such as GitLab or Harbor
- Every push reports the image digest to [later CI steps](docs/sm/docs/ci.md#pass-the-pushed-image-to-later-steps), so you deploy exactly what you built
- `provision-acr`/`provision-ecr`/`provision-gcp`/`provision-ghcr`/`provision-hub` → each runs (`build` ➝ `push`), prompting `Proceed with push? [y/N]` on a TTY unless `--yes` is passed
- [Docker with Smurf – Usage Guide](docs/sdkr/README.md)

---

### ⚓ Helm Command Wrapper (`selm`)
Simplify Helm operations:
- `create`, `install`, `diff`, `lint`, `list`, `status`, `template`, `upgrade`, `rollback`, `test`, `uninstall`, `init`, `debug`, `plugin`
- `install`, `upgrade` and `smurf deploy` have `--dry-run`, and `diff --comment` shows in the [pull request](docs/sm/docs/ci.md#comment-on-the-pull-request) what an upgrade would change
- `provision` → runs (`lint` ➝ `install` or `upgrade`), and stops when the chart has an error
- Values files [encrypted with SOPS](docs/sm/docs/selm.md#encrypted-values) are decrypted in memory, and `--kustomize` [patches a chart](docs/sm/docs/selm.md#kustomize-patches) that is not yours
- Warns when the CRDs of a chart are newer than those in the cluster, and `--update-crds` [updates them](docs/sm/docs/selm.md#custom-resource-definitions). Helm does neither
- Built on Helm 4. Releases made with Helm 3 keep working, and people still on the Helm 3 command can manage releases made by Smurf.
- [Helm with Smurf – Usage Guide](docs/selm/README.md)

---

### 🏗️ Terraform Command Wrapper (`stf`)
Easily manage Terraform workflows:
- `init`, `plan`, `apply`, `output`, `drift`, `validate`, `destroy`, `fmt`, `show`, `import`, `refresh`, `graph`, `state-list`, `state-rm`, `state-push`, `state-pull`
- `provision` → runs (`init` ➝ `plan` ➝ `apply` ➝ `output`); applying requires `--auto-approve` (default `false`)
- `init`, `plan`, `apply` and `destroy` take several directories, as in `--dir 'infra/*'`. `stf.dependsOn` in `smurf.yaml` sets [the order](docs/sm/docs/stf.md#apply-several-directories-in-order), and `destroy` reverses it
- `plan --out tfplan` and `apply --plan tfplan` with several directories apply [exactly what was reviewed](docs/sm/docs/stf.md#apply-reviewed-plans-of-several-directories)
- Works with [OpenTofu](docs/sm/docs/stf.md#opentofu) too: `stf.tool: tofu`
- `plan --comment` shows the changes in the [pull request](docs/sm/docs/ci.md#comment-on-the-pull-request) on GitHub or the merge request on GitLab
- [Terraform with Smurf – Usage Guide](docs/stf/README.md)

---

### 🚀 `smurf deploy` command
Reads `smurf.yaml`, builds the Docker image, pushes it to whichever registry is enabled, and (if `selm.deployHelm` is true) installs or upgrades the Helm release.
- `deploy` → runs (`build` ➝ `push` ➝ Helm install/upgrade), controlled by `--timeout` (seconds, default `600`)
- `--dir 'services/*' --parallel 4` deploys [several services](docs/sm/docs/deploy.md#several-services-in-one-repository), each with its own `smurf.yaml`
- `dependsOn` in a service's `smurf.yaml` deploys the ones it needs first
- Failed changes and drift can go to [Slack](docs/sm/docs/ci.md#slack-alerts): set `SMURF_SLACK_WEBHOOK`
- `--changed-since origin/main` skips services that did not change. `sdkr build` and `stf plan` have it too: see [Run only what changed](docs/sm/docs/ci.md#run-only-what-changed)

---

## 🤖 AI assistance

Add `--ai` to any command. When it fails, the error is explained in place:
what went wrong, and what to check first.

```console
$ smurf selm upgrade api ./chart --namespace prod --ai

🔍 ROOT CAUSE
- Image ghcr.io/acme/api:v2.3.1 does not exist in the registry.

📋 STEPS TO RESOLVE
1. Verify the image tag was published
   - List the tags of ghcr.io/acme/api
2. Correct the image reference in your values
   - Set image.tag to a tag that exists
3. Re-run the upgrade
```

### Output people can read

A deploy is reported as successful only after its pods are ready.

![smurf selm upgrade reporting a healthy release](docs/sm/docs/img/upgrade.svg)

### In any CI system

GitHub Actions, GitLab CI, CircleCI, Jenkins or anything that runs a container.
See [Use smurf in any CI system](docs/sm/docs/ci.md) for ready-made examples.

### For AI agents

`smurf mcp` lets Claude Code, Cursor, Copilot and other agents inspect your
infrastructure through smurf. Every tool is read-only.

```bash
claude mcp add smurf -- smurf mcp
```

| Ask | Tool |
|---|---|
| Why is the `api` release in `prod` failing? | `helm_status` |
| What is deployed, and at which version? | `helm_list` |
| What would this upgrade change? | `helm_diff` |
| What would an apply change? | `terraform_plan` |
| Does the real infrastructure still match the code? | `terraform_drift` |
| Which vulnerabilities does this image have? | `docker_scan` |

Scripts get the same answers with `-o json`: one document on stdout, logs on
stderr.

```console
$ smurf stf plan -o json 2>/dev/null | jq -c .data.summary
{"create":1,"update":0,"replace":0,"delete":0,"other":0}
```

[AGENTS.md](AGENTS.md) tells an agent how to use smurf safely and how to work on
this repository, and [llms.txt](llms.txt) lists the documentation. Details:
[AI agents and automation](docs/sm/docs/ai-agents.md).

### Free and offline

Point smurf at a local model and it costs nothing, needs no key, and sends
nothing off the machine:

```bash
export OPENAI_BASE_URL=http://localhost:11434/v1   # Ollama
export OPENAI_MODEL=llama3.2
smurf stf apply --ai
```

### Or bring your own key

Any OpenAI-compatible endpoint works, which is nearly all of them:

| Provider | `OPENAI_BASE_URL` |
|---|---|
| Ollama, llama.cpp, LM Studio | `http://localhost:11434/v1` |
| OpenRouter | `https://openrouter.ai/api/v1` |
| Groq | `https://api.groq.com/openai/v1` |
| DeepSeek | `https://api.deepseek.com` |
| OpenAI | unset (the default) |

| Variable | Effect |
|---|---|
| `OPENAI_API_KEY` | credential; not needed for a local endpoint |
| `OPENAI_BASE_URL` | any OpenAI-compatible endpoint |
| `OPENAI_MODEL` | model id, defaults to `gpt-4o-mini` |
| `SMURF_AI_NO_CACHE` | set to disable the response cache |
| `SMURF_AI_CACHE_TTL` | cache lifetime, defaults to 24h |

Before anything is sent, tokens, keys and `password=`/`token=`/`secret=` values
are redacted from the error text. Responses are cached on disk, so a pipeline
re-run does not pay for the same explanation twice.

---

## 🐙 GitHub Actions output

In Actions the useful line is usually hundreds of lines up the log. smurf
publishes the cause to the job summary instead, so it is the first thing on the
run, and attaches an annotation that also shows on the pull request.

```markdown
## ❌ Helm upgrade failed

**Release:** `api`  **Namespace:** `prod`

| Pod | Status | Reason |
|---|---|---|
| `api-7d9f` | ImagePullBackOff | image ghcr.io/acme/api:v2.3.1 does not exist in the registry |
| `api-7d9g` | Pending | no node can satisfy the pod's cpu, memory or placement requirements |
```

Nothing is printed differently in a terminal; the extra output appears only
inside Actions.

---

## ✅ Deploys are verified, not assumed

`smurf selm upgrade` waits for the release to become ready and fails if it does
not, within `--timeout`. A pod that cannot pull its image, cannot be scheduled,
or crashes on start is a failed upgrade rather than a warning, so a broken
deploy does not pass as a green job.

Use `--skip-verify` for a deliberate fire-and-forget rollout.

---

## 🧰 Credential Fallback from `smurf.yaml`

Smurf supports **automatic credential fallback**.  
If required credentials (like username or token) are not provided via CLI or environment variables, Smurf will read them directly from your `smurf.yaml` file. Values also support `${ENV_VAR}` interpolation.

See the [full `smurf.yaml` field reference](docs/sm/docs/configuration.md) for every supported key.

### Example
```yaml
sdkr:
  awsECR: false
  dockerHub: false
  ghcrRepo: false
  dockerfile: ""
  imageName: ""
selm:
  chartName: ""
  deployHelm: true
  fileName: ""
  namespace: ""
  releaseName: ""
  revision: 0
  ```

---

### ☁️ Multicloud Container Registry
Push images to multiple registries from one CLI:
- Supported: **AWS ECR**, **GCP GCR**, **Azure ACR**, **Docker Hub**
- Example:
  ```bash
  smurf sdkr push --help
  ```


## Contributors ✨ 

Big thanks to our contributors for elevating our project with their dedication and expertise! But, we do not wish to stop there, would like to invite contributions from the community in improving these projects and making them more versatile for better reach. Remember, every bit of contribution is immensely valuable, as, together, we are moving in only 1 direction, i.e. forward.

<a href="https://github.com/clouddrove/smurf/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=clouddrove/smurf" />
</a>
<br>
<br> 

Want to contribute? Read [CONTRIBUTING.md](CONTRIBUTING.md) for the development setup, project layout, and pull request conventions, and [SECURITY.md](SECURITY.md) for how to report vulnerabilities privately.

## License

This project is licensed under the Apache License 2.0 - see the [LICENSE](LICENSE) file for details.

## Feedback
Spot a bug or have thoughts to share with us? Let's squash it together! Log it in our [issue tracker](https://github.com/clouddrove/smurf/issues), feel free to drop us an email at [hello@clouddrove.com](mailto:hello@clouddrove.com).

Show some love with a ★ on [our GitHub](https://github.com/clouddrove/smurf)!  if our work has brightened your day! – your feedback fuels our journey!

## Join Our Slack Community

Join our vibrant open-source slack community and embark on an ever-evolving journey with CloudDrove; helping you in moving upwards in your career path.
Join our vibrant Open Source Slack Community and embark on a learning journey with CloudDrove. Grow with us in the world of DevOps and set your career on a path of consistency.

🌐💬What you'll get after joining this Slack community:

- 🚀 Encouragement to upgrade your best version.
- 🌈 Learning companionship with our DevOps squad.
- 🌱 Relentless growth with daily updates on new advancements in technologies.

Join our tech elites [Join Now][slack] 🚀



## Tap into our capabilities
We provide a platform for organizations to engage with experienced top-tier DevOps & Cloud services. Tap into our pool of certified engineers and architects to elevate your DevOps and Cloud Solutions.

At [CloudDrove][website], has extensive experience in designing, building & migrating environments, securing, consulting, monitoring, optimizing, automating, and maintaining complex and large modern systems. With remarkable client footprints in American & European corridors, our certified architects & engineers are ready to serve you as per your requirements & schedule. Write to us at [business@clouddrove.com](mailto:business@clouddrove.com).

Smurf is one of [CloudDrove's open-source Terraform modules and DevOps tools](https://clouddrove.com/open-source).

<p align="center">We are <b> The Cloud Experts!</b></p>
<hr />
<p align="center">We ❤️  <a href="https://github.com/clouddrove">Open Source</a> and you can check out <a href="https://registry.terraform.io/namespaces/clouddrove">our other modules</a> to get help with your new Cloud ideas.</p>

[website]: https://clouddrove.com
[blog]: https://blog.clouddrove.com
[slack]: https://www.launchpass.com/devops-talks
[github]: https://github.com/clouddrove
[linkedin]: https://linkedin.com/company/clouddrove
[twitter]: https://twitter.com/clouddrove/
[email]: https://clouddrove.com/contact
[terraform_modules]: https://github.com/clouddrove?utf8=%E2%9C%93&q=terraform-&type=&language=
