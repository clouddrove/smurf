#!/bin/bash
set -e

# Stdout belongs to smurf, whose output may be JSON or the MCP protocol. Send
# everything this script and the login tools print to stderr.
exec 3>&1 1>&2

# Debugging info
# echo "Starting entrypoint script..."
# echo "Current User: $(whoami)"
# echo "Working Directory: $(pwd)"
# echo "AWS Region: ${AWS_REGION:-not set}"
# echo "EKS Cluster: ${EKS_CLUSTER_NAME:-not set}"
# echo "GCP Project: ${GCP_PROJECT_ID:-not set}"
# echo "GKE Cluster: ${GKE_CLUSTER_NAME:-not set}"

# Function to check file existence and non-emptiness
check_file_exists() {
    if [ ! -s "$1" ]; then
        echo "Error: $1 is either missing or empty."
        exit 1
    fi
}

# ✅ Function to ensure required env vars are set
require_env() {
    for var in "$@"; do
        if [ -z "${!var}" ]; then
            echo "❌ Environment variable $var is required but not set."
            exit 1
        fi
    done
}

aws_eks_login() {
    if [[ -z "$AWS_ACCESS_KEY_ID" || -z "$AWS_SECRET_ACCESS_KEY" || -z "$AWS_DEFAULT_REGION" || -z "$EKS_CLUSTER_NAME" ]]; then
        echo "⚠️ Warning: Required environment variables not set. Please ensure the following are set:"
        echo "  - AWS_ACCESS_KEY_ID"
        echo "  - AWS_SECRET_ACCESS_KEY"
        echo "  - AWS_DEFAULT_REGION"
        echo "  - EKS_CLUSTER_NAME"
        echo "Skipping AWS and EKS login."
        return 1
    fi

    echo "🔹 Configuring AWS credentials..."
    aws configure set aws_access_key_id "$AWS_ACCESS_KEY_ID"
    aws configure set aws_secret_access_key "$AWS_SECRET_ACCESS_KEY"
    aws configure set default.region "$AWS_DEFAULT_REGION"
    echo "✅ AWS credentials configured successfully."

    # EKS Cluster Login
    echo "🔹 Getting EKS token for cluster: $EKS_CLUSTER_NAME..."
    aws eks update-kubeconfig --region "$AWS_DEFAULT_REGION" --name "$EKS_CLUSTER_NAME"
    if [ $? -eq 0 ]; then
        echo "✅ Successfully configured EKS cluster access."
    else
        echo "❌ Failed to configure EKS cluster access."
        return 1
    fi
}

# GCP & GKE Login
gcp_gke_login() {
  require_env GCP_PROJECT_ID GCP_REGION GKE_CLUSTER_NAME GOOGLE_APPLICATION_CREDENTIALS

  echo "🔹 Authenticating with GCP..."

  # Decode base64 GCP key if not present
  if [[ ! -f "$GOOGLE_APPLICATION_CREDENTIALS" && -n "$GCP_KEY_B64" ]]; then
    echo "$GCP_KEY_B64" | base64 -d > "$GOOGLE_APPLICATION_CREDENTIALS"
    echo "🔹 Decoded GCP key to $GOOGLE_APPLICATION_CREDENTIALS"
  fi

  if [[ ! -f "$GOOGLE_APPLICATION_CREDENTIALS" ]]; then
    echo "❌ GCP key file not found at $GOOGLE_APPLICATION_CREDENTIALS"
    exit 1
  fi

  gcloud auth activate-service-account --key-file="$GOOGLE_APPLICATION_CREDENTIALS"
  echo "🔹 Getting GKE credentials..."
  gcloud container clusters get-credentials "$GKE_CLUSTER_NAME" --region "$GCP_REGION" --project "$GCP_PROJECT_ID"
  echo "✅ GCP & GKE login complete."
}

# Docker login if credentials are provided
if [[ -n "$DOCKER_USERNAME" && -n "$DOCKER_PASSWORD" ]]; then
    echo "🔹 Logging into Docker Hub..."
    echo "$DOCKER_PASSWORD" | docker login --username "$DOCKER_USERNAME" --password-stdin
    echo "✅ Successfully logged into Docker Hub."
fi

# Authenticate based on provider
if [[ "$PROVIDER" == "aws" ]]; then
    echo "🔹 AWS authentication is enabled. Performing AWS login..."
    aws_eks_login
elif [[ "$PROVIDER" == "gcp" ]]; then
    echo "🔹 GCP authentication is enabled. Performing GCP login..."
    gcp_gke_login
# else
#     echo "⚠️ Unknown or unspecified provider: ${PROVIDER:-none}"
#     echo "⚠️ Skipping cloud provider authentication."
fi

# GitLab CI, Jenkins and other systems start the image with a shell and then run
# the job script in it. Pass that through instead of running "smurf sh".
case "$1" in
    sh|bash|cat|/*) exec "$@" 1>&3 3>&- ;;
    *) ;; # arguments of smurf
esac

# Some callers pass the whole command, or everything after the tool, as one
# string: "stf plan --dir infra" or stf "plan --dir infra". With so few
# arguments a space can only mean that, so split them. Longer lists are passed
# on as they are, because there a space belongs to a value. Nothing is printed,
# as the arguments may hold secrets.
if [[ $# -le 2 && "$1$2" =~ [[:space:]] ]]; then
    set -f
    # shellcheck disable=SC2048,SC2086
    set -- $*
fi

# An optional input that is not set often ends up as an empty last argument.
while [[ $# -gt 0 && -z "${!#}" ]]; do set -- "${@:1:$#-1}"; done

exec /usr/local/bin/smurf "$@" 1>&3 3>&-
