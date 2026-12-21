#!/usr/bin/env bash
# Deletes one dropbridge deployment made by launch.sh. It finds the resources by the tag
# dropbridge:deployment=<name> (and, for CloudFront, by that tag too), so it works from any machine and after a
# partial launch. It never selects anything by a looser tag, and it ignores terminated instances.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

usage() {
  cat <<'USAGE'
Usage: teardown.sh [--profile PROFILE] [--name NAME] [--region REGION] [--yes] [--list]

Deletes the deployment NAME in REGION: CloudFront distribution, instance, Elastic IP, key pair, security group, subnet,
route table, internet gateway, VPC. It prints what it found and asks you to type the name before deleting.
Uploaded files on the instance are deleted with it: copy them off first.

  --profile NAME   AWS CLI profile to use (DROPBRIDGE_AWS_PROFILE); wins over AWS_ACCESS_KEY_ID & co.
  --name NAME      the deployment (DROPBRIDGE_AWS_NAME, default: dropbridge)
  --region REGION  (DROPBRIDGE_AWS_REGION, then AWS_REGION, AWS_DEFAULT_REGION, the profile's region)
  --yes            do not ask (for scripts)
  --list           only show what would be deleted (--dry-run is the same)

Credentials come from the AWS CLI environment, as for launch.sh.
USAGE
}

YES=0
LIST=0
while [ $# -gt 0 ]; do
  case $1 in
    -h | --help) usage; exit 0 ;;
    --yes) YES=1; shift ;;
    --list | --dry-run) LIST=1; shift ;;
    --*=*) apply_flag "${1%%=*}" "${1#*=}" "--profile --name --region"; shift ;;
    --*) [ $# -ge 2 ] || die "$1 needs a value"; apply_flag "$1" "$2" "--profile --name --region"; shift 2 ;;
    *) usage >&2; die "unknown argument: $1" ;;
  esac
done

need aws; need jq
config
whoami_aws

# The CLI prints "None" for an empty result; keep one resource (or id pair) per line.
clean() { tr '\t' ' ' | sed -e '/^None$/d' -e '/^[[:space:]]*$/d'; }
TF=$(tagfilter)

discover() {
  CF_IDS=
  while read -r id arn; do
    [ -n "${id:-}" ] || continue
    owner_tag=$(aws cloudfront list-tags-for-resource --resource "$arn" --query "Tags.Items[?Key=='$TAG_KEY'].Value" --output text | clean || true)
    if [ "$owner_tag" = "$NAME" ]; then CF_IDS="$CF_IDS $id"; else echo "skipping CloudFront $id: its tag does not match" >&2; fi
  done < <(aws cloudfront list-distributions --query "DistributionList.Items[?Comment=='dropbridge:$NAME'].[Id,ARN]" --output text | clean || true)
  INSTANCES=$(aws ec2 describe-instances --filters "$TF" Name=instance-state-name,Values=pending,running,stopping,stopped --query 'Reservations[].Instances[].InstanceId' --output text | clean || true)
  ALLOCS=$(aws ec2 describe-addresses --filters "$TF" --query 'Addresses[].AllocationId' --output text | clean || true)
  KEYS=$(aws ec2 describe-key-pairs --filters "$TF" --query 'KeyPairs[].KeyName' --output text | clean || true)
  SGS=$(aws ec2 describe-security-groups --filters "$TF" --query 'SecurityGroups[].GroupId' --output text | clean || true)
  SUBNETS=$(aws ec2 describe-subnets --filters "$TF" --query 'Subnets[].SubnetId' --output text | clean || true)
  RTS=$(aws ec2 describe-route-tables --filters "$TF" --query 'RouteTables[].RouteTableId' --output text | clean || true)
  IGWS=$(aws ec2 describe-internet-gateways --filters "$TF" --query 'InternetGateways[].[InternetGatewayId,Attachments[0].VpcId]' --output text | clean || true)
  VPCS=$(aws ec2 describe-vpcs --filters "$TF" --query 'Vpcs[].VpcId' --output text | clean || true)
}

show() {
  local n=0 x
  for x in $CF_IDS; do echo "  CloudFront distribution  $x"; n=$((n + 1)); done
  for x in $INSTANCES; do echo "  instance                 $x"; n=$((n + 1)); done
  for x in $ALLOCS; do echo "  Elastic IP               $x"; n=$((n + 1)); done
  for x in $KEYS; do echo "  key pair                 $x"; n=$((n + 1)); done
  for x in $SGS; do echo "  security group           $x"; n=$((n + 1)); done
  for x in $SUBNETS; do echo "  subnet                   $x"; n=$((n + 1)); done
  for x in $RTS; do echo "  route table              $x"; n=$((n + 1)); done
  while read -r x _; do [ -n "$x" ] && { echo "  internet gateway         $x"; n=$((n + 1)); }; done <<<"$IGWS"
  for x in $VPCS; do echo "  VPC                      $x"; n=$((n + 1)); done
  FOUND=$n
}

say "looking for deployment \"$NAME\" in $REGION (account $ACCOUNT)"
discover
FOUND=0
show
if [ "$FOUND" = 0 ]; then
  say "nothing found"
  exit 0
fi
[ "$LIST" = 0 ] || exit 0

if [ "$YES" = 0 ]; then
  [ -t 0 ] || die "not a terminal: pass --yes to delete without asking"
  read -r -p "These will be deleted permanently, with the files on the instance. Type \"$NAME\" to continue: " answer
  [ "$answer" = "$NAME" ] || die "not confirmed, nothing deleted"
fi

FAILED=0
try() { if ! "$@"; then echo "  failed: $*" >&2; FAILED=1; return 1; fi; }
# Dependencies (the network interface of a terminated instance) can take a moment to disappear.
retry() { local _; for _ in 1 2 3 4 5 6 7 8; do "$@" 2>/dev/null && return 0; sleep 10; done; "$@"; }

for d in $CF_IDS; do
  say "deleting CloudFront distribution $d (it has to be disabled and redeployed first; a few minutes)"
  cfg=$(mktemp)
  etag=$(aws cloudfront get-distribution-config --id "$d" --query ETag --output text)
  aws cloudfront get-distribution-config --id "$d" --query DistributionConfig --output json | jq '.Enabled = false' >"$cfg"
  try aws cloudfront update-distribution --id "$d" --if-match "$etag" --distribution-config "file://$cfg" >/dev/null || true
  rm -f "$cfg"
  try aws cloudfront wait distribution-deployed --id "$d" || true
  etag=$(aws cloudfront get-distribution-config --id "$d" --query ETag --output text)
  try aws cloudfront delete-distribution --id "$d" --if-match "$etag" || true
done
if [ -n "$INSTANCES" ]; then
  say "terminating the instance"
  # shellcheck disable=SC2086
  try aws ec2 terminate-instances --instance-ids $INSTANCES >/dev/null || true
  # shellcheck disable=SC2086
  try aws ec2 wait instance-terminated --instance-ids $INSTANCES || true
fi
for a in $ALLOCS; do try retry aws ec2 release-address --allocation-id "$a" || true; done
for k in $KEYS; do try aws ec2 delete-key-pair --key-name "$k" >/dev/null || true; done
for g in $SGS; do try retry aws ec2 delete-security-group --group-id "$g" || true; done
for s in $SUBNETS; do try retry aws ec2 delete-subnet --subnet-id "$s" || true; done
for r in $RTS; do try retry aws ec2 delete-route-table --route-table-id "$r" || true; done
while read -r igw vpc; do
  [ -n "${igw:-}" ] || continue
  if [ -n "${vpc:-}" ]; then try aws ec2 detach-internet-gateway --internet-gateway-id "$igw" --vpc-id "$vpc" || true; fi
  try aws ec2 delete-internet-gateway --internet-gateway-id "$igw" || true
done <<<"$IGWS"
for v in $VPCS; do try retry aws ec2 delete-vpc --vpc-id "$v" || true; done

say "checking what is left"
discover
FOUND=0
show
if [ "$FOUND" != 0 ] || [ "$FAILED" != 0 ]; then
  die "some resources remain (listed above); run teardown.sh again, or look in the AWS console for the tag $TAG_KEY=$NAME"
fi
# The state directory holds the key and token of this deployment only; NAME is validated to be a plain word.
rm -rf "${STATE_DIR:?}"
say "deployment \"$NAME\" is gone"
