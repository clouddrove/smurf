---
hide: [navigation, toc]
description: Smurf is one command line for Docker, Helm and Terraform. Build and scan images, deploy charts and plan infrastructure the same way on a laptop and in CI.
---

<div class="hero" markdown>
<div class="wrap" markdown>
<div markdown>

# One command line for Docker, Helm and Terraform

Build and scan images, deploy charts and plan infrastructure. The same commands work on your laptop, in any CI system and for AI agents.

```bash
brew install clouddrove/homebrew-tap/smurf
```

<div class="actions" markdown>
[Deploy your first app](tutorial.md){ .md-button .md-button--primary }
[Install another way](installation.md){ .md-button }
</div>

</div>
<div markdown>

=== "Helm"

    ![smurf selm upgrade installing a release and listing its running pod](img/upgrade.svg){ .term }

=== "Terraform"

    ![smurf stf plan showing two resources that would be updated](img/plan-update.svg){ .term }

=== "Docker"

    ![smurf sdkr build finishing with the image size and platform](img/build.svg){ .term }

</div>
</div>
</div>

<div class="section" markdown>
<div class="wrap pair" markdown>
<div markdown>

## A deploy succeeds only when its pods are ready

Smurf watches the pods after an upgrade. If one does not start, the command fails and names the pod, the image and the reason, so you do not have to search with `kubectl`.

[How upgrades are checked](selm.md#upgrade)

</div>

![A failed smurf selm upgrade that names the pod and the missing image](img/failed.svg){ .term }

</div>
</div>

<div class="section" markdown>
<div class="wrap" markdown>

## See what an upgrade changes before it runs

`smurf selm diff` shows every object an upgrade would touch, with the values of Secrets hidden. It only reads from the cluster, so AI agents can use it too.

![A diff of a Deployment where replicas goes from 1 to 3](img/diff.svg){ .term }

[Review an upgrade](selm.md#diff)

</div>
</div>

<div class="section" markdown>
<div class="wrap" markdown>

## Apply exactly the plan that was reviewed

Save a plan, let someone read it, then apply that file. In CI the job summary shows what would change, with deletions first and secrets left out. `--comment` puts it in the pull request.

```bash
smurf stf plan --dir infra --out reviewed.tfplan
smurf stf apply reviewed.tfplan --dir infra
```

[Terraform commands](stf.md)

</div>
</div>

<div class="section" markdown>
<div class="wrap" markdown>

## One command for a whole repository

Name what depends on what, and Smurf applies the directories in that order. If one fails, those that need it are skipped. Services with their own `smurf.yaml` are deployed side by side.

```bash
smurf stf apply --dir 'infra/*'
smurf deploy --dir 'services/*' --parallel 4 --changed-since "$LAST_DEPLOYED_COMMIT"
```

[Apply in order](stf.md#apply-several-directories-in-order) and [deploy several services](deploy.md#several-services-in-one-repository)

</div>
</div>

<div class="section" markdown>
<div class="wrap" markdown>

## Runs in the CI system you already have

=== "GitHub Actions"

    ```yaml
    - uses: clouddrove/smurf@v1.5.0
      with:
        version: v1.5.0
    - run: smurf stf init --dir infra
    - run: smurf stf plan --dir infra
    ```

=== "GitLab CI"

    ```yaml
    plan:
      image:
        name: ghcr.io/clouddrove/smurf:v1.5.0
        entrypoint: [""]
      script:
        - smurf stf init --dir infra
        - smurf stf plan --dir infra
    ```

=== "CircleCI"

    ```yaml
    jobs:
      plan:
        docker:
          - image: ghcr.io/clouddrove/smurf:v1.5.0
        steps:
          - checkout
          - run: smurf stf init --dir infra
          - run: smurf stf plan --dir infra
    ```

=== "Jenkins"

    ```groovy
    agent {
      docker {
        image 'ghcr.io/clouddrove/smurf:v1.5.0'
        args '--entrypoint='
      }
    }
    ```

[Complete examples for each system](ci.md)

</div>
</div>

<div class="section" markdown>
<div class="wrap" markdown>

## AI agents can look, but not change anything

`smurf mcp` gives Claude Code, Cursor, Copilot and other agents six read-only tools. Scripts get the same answers with `-o json`.

| You ask | The agent uses |
|---|---|
| Why is the `api` release in `prod` failing? | `helm_status` |
| What is deployed, and at which version? | `helm_list` |
| What would this upgrade change? | `helm_diff` |
| What would an apply change? | `terraform_plan` |
| Does the real infrastructure still match the code? | `terraform_drift` |
| Which vulnerabilities does this image have? | `docker_scan` |

[Connect your agent](ai-agents.md)

</div>
</div>
