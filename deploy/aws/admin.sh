#!/usr/bin/env bash
# Opens an SSH tunnel to the admin page of a deployment made by launch.sh, first updating the SSH rule of its
# security group to your current public address (it changes when you move networks).
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

usage() {
  cat <<'USAGE'
Usage: admin.sh [--profile PROFILE] [--name NAME] [--region REGION] [--admin-port PORT]

Opens the admin tunnel of the deployment launch.sh made on this machine. Each option has a variable that is used when
the option is not given: DROPBRIDGE_AWS_NAME (default: dropbridge), DROPBRIDGE_AWS_REGION, DROPBRIDGE_AWS_ADMIN_PORT
(default: 8081). Credentials come from the AWS CLI environment. Press Ctrl+C to close the tunnel.
USAGE
}

while [ $# -gt 0 ]; do
  case $1 in
    -h | --help) usage; exit 0 ;;
    --*=*) apply_flag "${1%%=*}" "${1#*=}" "--profile --name --region --admin-port"; shift ;;
    --*) [ $# -ge 2 ] || die "$1 needs a value"; apply_flag "$1" "$2" "--profile --name --region --admin-port"; shift 2 ;;
    *) usage >&2; die "unknown argument: $1" ;;
  esac
done

need aws; need ssh; need curl
config
whoami_aws
[ -f "$STATE_DIR/deployment.env" ] || die "no saved deployment \"$NAME\" in $STATE_DIR (it was launched from another machine, or is gone)"
# shellcheck source=/dev/null
. "$STATE_DIR/deployment.env"
[ -n "${SG:-}" ] && [ -n "${HOST:-}" ] || die "$STATE_DIR/deployment.env is incomplete: the launch did not finish"

ip=$(curl -fsS -m 8 https://checkip.amazonaws.com 2>/dev/null | tr -d '[:space:]' || true)
[[ $ip =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || die "could not detect your public address"
# shellcheck disable=SC2016  # the backticks are JMESPath literals, not shell
old=$(aws ec2 describe-security-groups --group-ids "$SG" --query 'SecurityGroups[0].IpPermissions[?FromPort==`22`].IpRanges[].CidrIp' --output text)
if [[ " ${old//$'\t'/ } " != *" $ip/32 "* ]]; then
  say "allowing SSH from $ip"
  for c in ${old//None/}; do
    aws ec2 revoke-security-group-ingress --group-id "$SG" --ip-permissions "IpProtocol=tcp,FromPort=22,ToPort=22,IpRanges=[{CidrIp=$c}]" >/dev/null
  done
  aws ec2 authorize-security-group-ingress --group-id "$SG" --ip-permissions \
    "IpProtocol=tcp,FromPort=22,ToPort=22,IpRanges=[{CidrIp=$ip/32,Description=dropbridge-admin-ssh}]" >/dev/null
fi

PORT=${DROPBRIDGE_AWS_ADMIN_PORT:-8081}
[[ $PORT =~ ^[0-9]+$ ]] || die "DROPBRIDGE_AWS_ADMIN_PORT must be a number"
if (exec 3<>"/dev/tcp/127.0.0.1/$PORT") 2>/dev/null; then die "local port $PORT is already in use; set DROPBRIDGE_AWS_ADMIN_PORT"; fi
say "admin page: http://localhost:$PORT   (admin token: $STATE_DIR/admin-token)   Ctrl+C closes the tunnel"
ssh_opts
exec ssh -N "${SSH_OPTS[@]}" -L "localhost:$PORT:127.0.0.1:8081" "ec2-user@$HOST"
