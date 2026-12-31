# Stage 1: Build smurf
FROM golang:1.27-alpine AS builder

ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown

RUN apk add --no-cache git
WORKDIR /app
COPY . .
# -s -w leaves out debug data, which is half of the download. Stack traces still work.
RUN go build -trimpath -ldflags "-s -w -X 'github.com/clouddrove/smurf/cmd.version=${VERSION}' -X 'github.com/clouddrove/smurf/cmd.commit=${COMMIT}' -X 'github.com/clouddrove/smurf/cmd.date=${DATE}'" -o smurf main.go

# Stage 2: Download the tools. The image gets only what lands in /out.
# Each one is a pinned release whose sha256 is checked before anything runs.
FROM alpine:3.25 AS tools

RUN apk add --no-cache bash curl python3
RUN mkdir -p /out/bin /out/gcloud
WORKDIR /tmp

# Checksum from the published terraform_1.5.7_SHA256SUMS.
ARG TERRAFORM_VERSION=1.5.7
ARG TERRAFORM_SHA256=c0ed7bc32ee52ae255af9982c8c88a7a4c610485cf1d55feeb037eab75fa082c
RUN curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 -o terraform.zip \
      "https://releases.hashicorp.com/terraform/${TERRAFORM_VERSION}/terraform_${TERRAFORM_VERSION}_linux_amd64.zip" && \
    echo "${TERRAFORM_SHA256}  terraform.zip" | sha256sum -c - && \
    unzip terraform.zip terraform -d /out/bin

ARG TRIVY_VERSION=0.74.0
ARG TRIVY_SHA256=2ae6fe3ee734b7fdf11335663e18c75ea12dccc76062f09f164a3b0f8be4371a
RUN curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 -o trivy.tar.gz \
      "https://github.com/aquasecurity/trivy/releases/download/v${TRIVY_VERSION}/trivy_${TRIVY_VERSION}_Linux-64bit.tar.gz" && \
    echo "${TRIVY_SHA256}  trivy.tar.gz" | sha256sum -c - && \
    tar -xzf trivy.tar.gz -C /out/bin trivy

# Decrypts values files. Checksum from the published sops-v3.13.3.checksums.txt.
ARG SOPS_VERSION=3.13.3
ARG SOPS_SHA256=e5bec3346a873ae91d871550f3e698c1aad962aff462a080e40f25fde17fef6b
RUN curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 -o /out/bin/sops \
      "https://github.com/getsops/sops/releases/download/v${SOPS_VERSION}/sops-v${SOPS_VERSION}.linux.amd64" && \
    echo "${SOPS_SHA256}  /out/bin/sops" | sha256sum -c - && \
    chmod 755 /out/bin/sops

# gcloud, and the plugin that logs in to GKE clusters. Left out, because smurf
# never uses them: a second Python (gcloud takes the one of Alpine), gsutil, bq,
# compiled Python files, and the backup that installing a component makes.
ARG GCLOUD_VERSION=583.0.0
ARG GCLOUD_SHA256=84c5e4798836bda13aa82c3e84fa1acd0c4e4ca5318f7141052e3a5a26a7cc97
RUN curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 -o gcloud.tar.gz \
      "https://dl.google.com/dl/cloudsdk/channels/rapid/downloads/google-cloud-cli-${GCLOUD_VERSION}-linux-x86_64.tar.gz" && \
    echo "${GCLOUD_SHA256}  gcloud.tar.gz" | sha256sum -c - && \
    tar -xzf gcloud.tar.gz && \
    google-cloud-sdk/install.sh --quiet --usage-reporting=false --path-update=false && \
    google-cloud-sdk/bin/gcloud components install gke-gcloud-auth-plugin --quiet
RUN tar -c \
      --exclude=google-cloud-sdk/.install/.backup \
      --exclude=google-cloud-sdk/platform/bundledpythonunix \
      --exclude=google-cloud-sdk/platform/gsutil \
      --exclude=google-cloud-sdk/platform/bq \
      --exclude=google-cloud-sdk/bin/gsutil \
      --exclude=google-cloud-sdk/bin/bq \
      --exclude=__pycache__ \
      google-cloud-sdk | tar -x -C /out/gcloud

# Stage 3: The image
FROM alpine:3.25

# Only what smurf, the entrypoint or a pipeline around them runs.
# python3 is listed explicitly because the Google Cloud CLI needs it: it
# arrives today only as a transitive dependency of aws-cli, which would take
# gcloud down with it if that ever changed.
RUN apk add --no-cache \
    bash \
    curl \
    git \
    jq \
    docker-cli \
    docker-cli-buildx \
    aws-cli \
    python3

ENV CLOUDSDK_INSTALL_DIR=/usr/local/gcloud
ENV PATH=$PATH:/usr/local/gcloud/google-cloud-sdk/bin

COPY --from=tools /out/gcloud /usr/local/gcloud
COPY --from=tools /out/bin /usr/local/bin
COPY --chmod=755 entrypoint.sh /usr/local/bin/
COPY --from=builder /app/smurf /usr/local/bin/smurf

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
