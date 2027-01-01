---
description: Complete pipelines that build an image and push it to Amazon ECR, GitLab, GHCR, Docker Hub, Azure ACR or Google Artifact Registry, from GitHub Actions and GitLab CI.
---

# Push to your registry

Complete pipelines for each registry, for GitHub Actions and GitLab CI, and [for CircleCI and Jenkins](#circleci-and-jenkins). Replace the account, region and image names with yours.

| Registry | Command | Login |
|---|---|---|
| [Amazon ECR](#amazon-ecr) | `provision-ecr` | AWS role or keys |
| [GitLab](#gitlab-container-registry) | `provision-registry` | `docker login` |
| [GHCR](#github-container-registry) | `provision-ghcr` | `GITHUB_USERNAME`, `GITHUB_TOKEN` |
| [Docker Hub](#docker-hub) | `provision-hub` | `DOCKER_USERNAME`, `DOCKER_PASSWORD` |
| [Azure ACR](#azure-container-registry) | `provision-acr` | Azure login |
| [Google Artifact Registry](#google-artifact-registry) | `provision-gcp` | Google credentials |

Each command builds the `Dockerfile` in the current directory and pushes the image. Use the commit as the tag, so that every build has its own image.

## GitLab: shared setup

The GitLab examples below extend this job. Put it at the top of `.gitlab-ci.yml`:

```yaml
.smurf:
  image:
    name: ghcr.io/clouddrove/smurf:v1.5.0
    entrypoint: [""]
  services:
    - docker:29-dind
  variables:
    DOCKER_HOST: tcp://docker:2376
    DOCKER_TLS_CERTDIR: /certs
    DOCKER_TLS_VERIFY: "1"
    DOCKER_CERT_PATH: /certs/client
  before_script:
    - timeout 60 sh -c 'until docker info >/dev/null 2>&1; do sleep 1; done'
```

It starts a Docker daemon next to the job and waits until it answers. This works on the hosted Linux runners of GitLab.com. Your own runner needs `privileged = true` and `"/certs/client"` in its `volumes`.

## Amazon ECR

Both examples use a role instead of stored keys. AWS has to trust GitHub or GitLab first: [setup for GitHub](https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-in-aws), [setup for GitLab](https://docs.gitlab.com/ci/cloud_services/aws/).

=== "GitHub Actions"

    ```yaml
    name: Build
    on:
      push:
        branches: [main]
    permissions:
      contents: read
      id-token: write # lets the job ask AWS for the role
    jobs:
      build:
        runs-on: ubuntu-latest
        steps:
          - uses: actions/checkout@v7
          - uses: clouddrove/smurf@v1.5.0
            with:
              version: v1.5.0
          - uses: aws-actions/configure-aws-credentials@v6
            with:
              role-to-assume: arn:aws:iam::123456789012:role/ci-push
              aws-region: eu-west-1
          - id: push
            run: smurf sdkr provision-ecr "123456789012.dkr.ecr.eu-west-1.amazonaws.com/api:$GITHUB_SHA" --yes
          - run: echo "Pushed ${{ steps.push.outputs.image }}"
    ```

=== "GitLab CI"

    ```yaml
    build:
      extends: .smurf
      id_tokens:
        AWS_ID_TOKEN:
          aud: sts.amazonaws.com # the audience of the identity provider in AWS
      variables:
        AWS_ROLE_ARN: arn:aws:iam::123456789012:role/ci-push
        AWS_WEB_IDENTITY_TOKEN_FILE: /tmp/aws-token
      script:
        - printf '%s' "$AWS_ID_TOKEN" > "$AWS_WEB_IDENTITY_TOKEN_FILE"
        - smurf sdkr provision-ecr "123456789012.dkr.ecr.eu-west-1.amazonaws.com/api:$CI_COMMIT_SHA" --yes
      rules:
        - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
    ```

The region comes from the image name. With access keys instead of a role, set `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` and leave out the role.

The role needs this policy. smurf creates the repository if it does not exist. Without `ecr:CreateRepository`, create it yourself first.

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "ecr:GetAuthorizationToken",
      "Resource": "*"
    },
    {
      "Effect": "Allow",
      "Action": [
        "ecr:DescribeRepositories",
        "ecr:CreateRepository",
        "ecr:BatchCheckLayerAvailability",
        "ecr:BatchGetImage",
        "ecr:InitiateLayerUpload",
        "ecr:UploadLayerPart",
        "ecr:CompleteLayerUpload",
        "ecr:PutImage"
      ],
      "Resource": "arn:aws:ecr:eu-west-1:123456789012:repository/api"
    }
  ]
}
```

### Build, push to ECR and deploy to EKS

`smurf deploy` does all of it, with one `smurf.yaml` for both systems:

```yaml
sdkr:
  awsECR: true
  imageName: 123456789012.dkr.ecr.eu-west-1.amazonaws.com/api:${TAG}
selm:
  deployHelm: true
  releaseName: api
  namespace: production
  chartName: ./chart
  atomic: true # roll back if the new pods do not become ready
```

=== "GitHub Actions"

    ```yaml
    name: Deploy
    on:
      push:
        branches: [main]
    permissions:
      contents: read
      id-token: write
    concurrency: deploy-production
    jobs:
      deploy:
        runs-on: ubuntu-latest
        env:
          TAG: ${{ github.sha }}
        steps:
          - uses: actions/checkout@v7
          - uses: clouddrove/smurf@v1.5.0
            with:
              version: v1.5.0
          - uses: aws-actions/configure-aws-credentials@v6
            with:
              role-to-assume: arn:aws:iam::123456789012:role/ci-deploy
              aws-region: eu-west-1
          - run: aws eks update-kubeconfig --name production --region eu-west-1
          - run: smurf deploy
    ```

=== "GitLab CI"

    ```yaml
    deploy:
      extends: .smurf
      id_tokens:
        AWS_ID_TOKEN:
          aud: sts.amazonaws.com
      variables:
        TAG: $CI_COMMIT_SHA
        AWS_ROLE_ARN: arn:aws:iam::123456789012:role/ci-deploy
        AWS_WEB_IDENTITY_TOKEN_FILE: /tmp/aws-token
        SMURF_SUMMARY_FILE: $CI_PROJECT_DIR/smurf-summary.md
      script:
        - printf '%s' "$AWS_ID_TOKEN" > "$AWS_WEB_IDENTITY_TOKEN_FILE"
        - aws eks update-kubeconfig --name production --region eu-west-1
        - smurf deploy
      resource_group: production
      rules:
        - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
      artifacts:
        when: always
        paths: [smurf-summary.md]
    ```

The role also needs `eks:DescribeCluster`, and an [EKS access entry](https://docs.aws.amazon.com/eks/latest/userguide/access-entries.html) that allows it to change the namespace.

## GitLab container registry

GitLab provides the address and the login, so there is nothing to configure:

```yaml
build:
  extends: .smurf
  script:
    - echo "$CI_REGISTRY_PASSWORD" | docker login "$CI_REGISTRY" -u "$CI_REGISTRY_USER" --password-stdin
    - smurf sdkr build "$CI_REGISTRY_IMAGE:$CI_COMMIT_SHA"
    - smurf sdkr scan "$CI_REGISTRY_IMAGE:$CI_COMMIT_SHA" --fail-on critical --ignore-unfixed
    - smurf sdkr push registry "$CI_REGISTRY_IMAGE:$CI_COMMIT_SHA"
```

The image is pushed only if the scan passes. Without a scan, `smurf sdkr provision-registry` builds and pushes in one step.

To give the image to a later job, let smurf write it to a `dotenv` report:

```yaml
build:
  extends: .smurf
  variables:
    SMURF_OUTPUT_FILE: $CI_PROJECT_DIR/build.env
  script:
    - echo "$CI_REGISTRY_PASSWORD" | docker login "$CI_REGISTRY" -u "$CI_REGISTRY_USER" --password-stdin
    - smurf sdkr provision-registry "$CI_REGISTRY_IMAGE:$CI_COMMIT_SHA" --yes
  artifacts:
    reports:
      dotenv: build.env

show:
  needs: [build]
  script:
    - echo "Pushed $image" # repository@sha256:...
```

## GitHub Container Registry

=== "GitHub Actions"

    ```yaml
    name: Build
    on:
      push:
        branches: [main]
    permissions:
      contents: read
      packages: write
    jobs:
      build:
        runs-on: ubuntu-latest
        env:
          GITHUB_USERNAME: ${{ github.actor }}
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        steps:
          - uses: actions/checkout@v7
          - uses: clouddrove/smurf@v1.5.0
            with:
              version: v1.5.0
          - run: smurf sdkr provision-ghcr "ghcr.io/acme/api:$GITHUB_SHA" --yes
    ```

=== "GitLab CI"

    ```yaml
    # GITHUB_USERNAME and GITHUB_TOKEN are CI/CD variables. The token is a
    # classic personal access token with the scope write:packages.
    build:
      extends: .smurf
      script:
        - smurf sdkr provision-ghcr "ghcr.io/acme/api:$CI_COMMIT_SHA" --yes
    ```

The owner in the image name must be in lower case.

## Docker Hub

Create an [access token](https://docs.docker.com/security/access-tokens/) and use it as the password.

=== "GitHub Actions"

    ```yaml
    name: Build
    on:
      push:
        branches: [main]
    permissions:
      contents: read
    jobs:
      build:
        runs-on: ubuntu-latest
        env:
          DOCKER_USERNAME: ${{ vars.DOCKER_USERNAME }}
          DOCKER_PASSWORD: ${{ secrets.DOCKER_PASSWORD }}
        steps:
          - uses: actions/checkout@v7
          - uses: clouddrove/smurf@v1.5.0
            with:
              version: v1.5.0
          - run: smurf sdkr provision-hub "acme/api:$GITHUB_SHA" --yes
    ```

=== "GitLab CI"

    ```yaml
    # DOCKER_USERNAME and DOCKER_PASSWORD are masked CI/CD variables.
    build:
      extends: .smurf
      script:
        - smurf sdkr provision-hub "acme/api:$CI_COMMIT_SHA" --yes
    ```

## Azure Container Registry

smurf logs in with the admin user of the registry, so turn it on once: `az acr update --name acmeregistry --admin-enabled true`. The identity in the pipeline needs permission to read the registry and list its credentials, for example the role Contributor on the registry.

=== "GitHub Actions"

    ```yaml
    name: Build
    on:
      push:
        branches: [main]
    permissions:
      contents: read
      id-token: write
    jobs:
      build:
        runs-on: ubuntu-latest
        steps:
          - uses: actions/checkout@v7
          - uses: clouddrove/smurf@v1.5.0
            with:
              version: v1.5.0
          - uses: azure/login@v3
            with:
              client-id: ${{ vars.AZURE_CLIENT_ID }}
              tenant-id: ${{ vars.AZURE_TENANT_ID }}
              subscription-id: ${{ vars.AZURE_SUBSCRIPTION_ID }}
          - run: |
              smurf sdkr provision-acr "api:$GITHUB_SHA" --yes \
                --subscription-id "${{ vars.AZURE_SUBSCRIPTION_ID }}" \
                --resource-group acme --registry-name acmeregistry
    ```

=== "GitLab CI"

    ```yaml
    # AZURE_CLIENT_ID, AZURE_TENANT_ID, AZURE_CLIENT_SECRET and
    # AZURE_SUBSCRIPTION_ID are CI/CD variables of a service principal.
    build:
      extends: .smurf
      script:
        - >
          smurf sdkr provision-acr "api:$CI_COMMIT_SHA" --yes
          --subscription-id "$AZURE_SUBSCRIPTION_ID"
          --resource-group acme --registry-name acmeregistry
    ```

The image becomes `acmeregistry.azurecr.io/api:COMMIT`.

## Google Artifact Registry

Create the repository first. The service account needs the role Artifact Registry Writer.

=== "GitHub Actions"

    ```yaml
    name: Build
    on:
      push:
        branches: [main]
    permissions:
      contents: read
      id-token: write
    jobs:
      build:
        runs-on: ubuntu-latest
        steps:
          - uses: actions/checkout@v7
          - uses: clouddrove/smurf@v1.5.0
            with:
              version: v1.5.0
          - uses: google-github-actions/auth@v3
            with:
              workload_identity_provider: projects/123456789/locations/global/workloadIdentityPools/github/providers/github
              service_account: ci-push@acme-prod.iam.gserviceaccount.com
          - run: smurf sdkr provision-gcp "europe-west1-docker.pkg.dev/acme-prod/apps/api:$GITHUB_SHA" --yes
    ```

=== "GitLab CI"

    ```yaml
    # GOOGLE_APPLICATION_CREDENTIALS is a CI/CD variable of type File that holds
    # the JSON key of the service account.
    build:
      extends: .smurf
      script:
        - smurf sdkr provision-gcp "europe-west1-docker.pkg.dev/acme-prod/apps/api:$CI_COMMIT_SHA" --yes
    ```

## CircleCI and Jenkins

Both build with the same commands. Here with Amazon ECR:

=== "CircleCI"

    ```yaml
    version: 2.1
    jobs:
      build:
        docker:
          - image: ghcr.io/clouddrove/smurf:v1.5.0
        environment:
          AWS_ROLE_ARN: arn:aws:iam::123456789012:role/ci-push
          AWS_WEB_IDENTITY_TOKEN_FILE: /tmp/aws-token
        steps:
          - checkout
          - setup_remote_docker
          - run: printf '%s' "$CIRCLE_OIDC_TOKEN_V3" > "$AWS_WEB_IDENTITY_TOKEN_FILE"
          - run: smurf sdkr provision-ecr "123456789012.dkr.ecr.eu-west-1.amazonaws.com/api:$CIRCLE_SHA1" --yes
    workflows:
      main:
        jobs:
          - build:
              filters:
                branches:
                  only: main
    ```

=== "Jenkins"

    ```groovy
    pipeline {
      agent {
        docker {
          image 'ghcr.io/clouddrove/smurf:v1.5.0'
          // 999 is the ID of the docker group on the agent: getent group docker
          args '--entrypoint= -v /var/run/docker.sock:/var/run/docker.sock --group-add 999'
        }
      }
      environment {
        HOME = "${WORKSPACE}"
      }
      stages {
        stage('Build') {
          when { branch 'main' }
          steps {
            withCredentials([usernamePassword(credentialsId: 'aws-ecr',
                usernameVariable: 'AWS_ACCESS_KEY_ID', passwordVariable: 'AWS_SECRET_ACCESS_KEY')]) {
              sh 'smurf sdkr provision-ecr "123456789012.dkr.ecr.eu-west-1.amazonaws.com/api:$GIT_COMMIT" --yes'
            }
          }
        }
      }
    }
    ```

CircleCI needs a [role that trusts your organization](https://circleci.com/docs/guides/permissions-authentication/openid-connect-tokens/). Jenkins uses the Docker of the agent, and access to its socket is equivalent to root on that machine, so use it only on agents you trust. `when { branch }` works in a multibranch pipeline.

## When a push fails

| Message | Cause |
|---|---|
| `the image is for registry ..., but the AWS credentials are for ...` | The role or keys belong to another AWS account than the image name |
| `missing required GHCR credentials` | `GITHUB_USERNAME` or `GITHUB_TOKEN` is not set under `env` |
| `Cannot connect to the Docker daemon` on GitLab | The job does not extend `.smurf`, or the runner is not privileged |

Builds are slow because every runner starts empty? See [Faster builds in CI](sdkr.md#faster-builds-in-ci). For Terraform in these systems, see [Any CI system](ci.md).
