#!/usr/bin/env bash
# Shared by launch.sh, teardown.sh and admin.sh. Sourced, not run.
# shellcheck disable=SC2034  # variables are used by the scripts that source this file

die() { echo "error: $*" >&2; exit 1; }
say() { echo "==> $*"; }
need() { command -v "$1" >/dev/null 2>&1 || die "$1 is required but not installed"; }

# Reads the DROPBRIDGE_AWS_* settings. AWS credentials and the profile come from the standard AWS CLI
# environment (AWS_PROFILE, AWS_ACCESS_KEY_ID, ...), never from here.
config() {
  export AWS_PAGER=""
  NAME=${DROPBRIDGE_AWS_NAME:-dropbridge}
  [[ $NAME =~ ^[a-z0-9][a-z0-9-]{0,30}$ ]] || die "DROPBRIDGE_AWS_NAME must be lowercase letters, digits and dashes (max 31)"
  REGION=${DROPBRIDGE_AWS_REGION:-${AWS_REGION:-${AWS_DEFAULT_REGION:-$(aws configure get region 2>/dev/null || true)}}}
  [ -n "$REGION" ] || die "no AWS region: set DROPBRIDGE_AWS_REGION, AWS_REGION or a region in your AWS profile"
  export AWS_REGION=$REGION AWS_DEFAULT_REGION=$REGION
  STATE_DIR=${XDG_STATE_HOME:-$HOME/.local/state}/dropbridge-aws/$NAME
  TAG_KEY="dropbridge:deployment"
}

# Fails early, and says what to do, when the credentials do not work.
whoami_aws() {
  local hint="Log in first, for example: aws sso login --profile <name>"
  if [ -n "${AWS_ACCESS_KEY_ID:-}" ] && [ -n "${AWS_PROFILE:-}" ]; then
    hint="AWS_ACCESS_KEY_ID is set in your environment and takes precedence over AWS_PROFILE: unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN, or refresh them"
  fi
  CALLER=$(aws sts get-caller-identity --query Arn --output text 2>&1) ||
    die "AWS credentials do not work ($(sed -n '/./{p;q}' <<<"$CALLER")). $hint"
  ACCOUNT=$(aws sts get-caller-identity --query Account --output text)
  OWNER=${DROPBRIDGE_AWS_OWNER:-${CALLER##*/}}
  OWNER=$(printf '%s' "$OWNER" | tr -c 'A-Za-z0-9._@-' '-')
}

# Tag specification for create calls, so a resource is never untagged, even if the script dies right after.
tagspec() {
  printf 'ResourceType=%s,Tags=[{Key=Name,Value=dropbridge-%s},{Key=%s,Value=%s},{Key=Owner,Value=%s},{Key=dropbridge:managed-by,Value=deploy/aws}]' \
    "$1" "$NAME" "$TAG_KEY" "$NAME" "${OWNER:-unknown}"
}
tagfilter() { printf 'Name=tag:%s,Values=%s' "$TAG_KEY" "$NAME"; }

ssh_opts() {
  SSH_OPTS=(-i "$STATE_DIR/key.pem" -o StrictHostKeyChecking=accept-new -o "UserKnownHostsFile=$STATE_DIR/known_hosts" -o ConnectTimeout=8 -o LogLevel=ERROR)
}

# Command-line options win over the DROPBRIDGE_AWS_* variables: --flag value (or --flag=value) sets the variable.
# $3 lists the flags the calling script accepts.
apply_flag() {
  local flag=$1 val=$2 allowed=$3 var
  case " $allowed " in *" $flag "*) ;; *) die "unknown option: $flag (see --help)" ;; esac
  case $flag in
    --name) var=DROPBRIDGE_AWS_NAME ;;
    --region) var=DROPBRIDGE_AWS_REGION ;;
    --instance-type) var=DROPBRIDGE_AWS_INSTANCE_TYPE ;;
    --disk-gb) var=DROPBRIDGE_AWS_DISK_GB ;;
    --version) var=DROPBRIDGE_AWS_VERSION ;;
    --vpc-cidr) var=DROPBRIDGE_AWS_VPC_CIDR ;;
    --ssh-cidr) var=DROPBRIDGE_AWS_SSH_CIDR ;;
    --owner) var=DROPBRIDGE_AWS_OWNER ;;
    --notify-url) var=DROPBRIDGE_NOTIFY_URL ;;
    --admin-port) var=DROPBRIDGE_AWS_ADMIN_PORT ;;
    *) die "unknown option: $flag" ;;
  esac
  export "$var=$val"
}
