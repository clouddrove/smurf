---
description: Build an image, scan it, deploy it with Helm, recover from a bad deploy and apply a Terraform plan, all with Smurf.
---

# Deploy your first app

In about 15 minutes you build a small web server, scan it, deploy it to a local Kubernetes cluster, break it, and roll it back. The last step applies a Terraform plan. Nothing here needs a cloud account.

**You need** [Smurf](installation.md), Docker, [kind](https://kind.sigs.k8s.io) for the cluster, [Trivy](https://trivy.dev) for the scan, and Terraform for the last step. You do not need the `helm` command.

The pictures show the real output of these commands.

## 1. Create the project

```bash
mkdir hello && cd hello
echo '<h1>Hello from smurf</h1>' > index.html
```

Save this as `Dockerfile`:

```dockerfile
FROM nginx:stable-alpine
COPY index.html /usr/share/nginx/html/
```

## 2. Build the image

```bash
smurf sdkr build hello:v1.0.0
```

![Build output ending with BUILD SUCCESS, the platform and the size](img/build.svg){ .term }

## 3. Scan it

```bash
smurf sdkr scan hello:v1.0.0 --fail-on high
```

![Scan output with the number of vulnerabilities and an error at the end](img/scan.svg){ .term }

`--fail-on high` exits with code 1 when the image has a HIGH or CRITICAL issue, which stops a pipeline. The nginx image in this example had some on the day of the picture. Yours may differ. Add `--ignore-unfixed` to skip issues that have no fix yet.

## 4. Deploy it with Helm

Create a cluster and load the image into it:

```bash
kind create cluster --name hello
kind load docker-image hello:v1.0.0 --name hello
```

Check that you are on the right cluster before you deploy anything:

```bash
kubectl config current-context
```

It must print `kind-hello`. Now create a chart:

```bash
smurf selm create chart
```

In `chart/values.yaml`, set the image:

```yaml
image:
  repository: hello
  pullPolicy: IfNotPresent
  tag: "v1.0.0"
```

Check the chart, then deploy it:

```bash
smurf selm lint ./chart
smurf selm upgrade hello ./chart -n demo --install
```

![The release is deployed and its pod is running](img/upgrade.svg){ .term }

`--install` creates the release the first time, so the same command works for every deploy. To see the page, run `kubectl -n demo port-forward service/hello-chart 8080:80` and open <http://localhost:8080>.

Want to see what the next upgrade changes before you run it? `diff` compares it with the release in the cluster and changes nothing:

```bash
smurf selm diff hello ./chart -n demo --set replicaCount=3
```

![A diff of the Deployment where replicas goes from 1 to 3](img/diff.svg){ .term }

## 5. Break it, and roll back

Deploy a tag that does not exist:

```bash
smurf selm upgrade hello ./chart -n demo --set image.tag=v9.9.9 --timeout 15
```

![The upgrade fails and names the pod and the missing image](img/failed.svg){ .term }

The command fails and says which pod is stuck and why. The old pod still serves traffic. Find the last good revision and return to it:

```bash
smurf selm history hello -n demo
smurf selm rollback hello 1 -n demo
```

![The revision history of the release](img/history.svg){ .term }

To roll back automatically, add `--atomic` to the upgrade.

## 6. Plan and apply with Terraform

This example uses `terraform_data`, which creates nothing outside the state file. Save it as `infra/main.tf`:

```hcl
variable "environment" {
  type    = string
  default = "staging"
}

resource "terraform_data" "network" {
  input = "network-${var.environment}"
}

resource "terraform_data" "database" {
  input = "database-${var.environment}"
}

output "network" {
  value = terraform_data.network.output
}
```

Save a plan:

```bash
smurf stf init --dir infra
smurf stf plan --dir infra --out reviewed
```

![The plan creates two resources and is saved to a file](img/plan.svg){ .term }

Apply exactly that plan:

```bash
smurf stf apply reviewed --dir infra
```

![The two resources are created](img/apply.svg){ .term }

Later, check whether something changed outside Terraform:

```bash
smurf stf drift --dir infra
```

![No drift detected](img/drift.svg){ .term }

## Clean up

```bash
kind delete cluster --name hello
smurf stf destroy --dir infra
```

## Next

- [Run it in your CI system](ci.md)
- [Build, push and deploy with one command](deploy.md)
- [Let an AI agent inspect your releases](ai-agents.md)
