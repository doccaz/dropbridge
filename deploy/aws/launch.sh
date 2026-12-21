#!/usr/bin/env bash
# Launches a temporary dropbridge on AWS EC2, reachable over HTTPS through CloudFront. See README.md.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

usage() {
  cat <<'USAGE'
Usage: launch.sh [options]

Creates an isolated VPC, one EC2 instance running dropbridge and Caddy, an Elastic IP and a CloudFront
distribution (the HTTPS front, with an AWS-managed certificate). Everything is tagged dropbridge:deployment=<name>.
Credentials come from the AWS CLI environment (AWS_PROFILE, AWS_ACCESS_KEY_ID, ...).

Options (each also has an environment variable, used when the option is not given; the option wins):
  --profile NAME         AWS CLI profile to use; wins over AWS_ACCESS_KEY_ID & co. in your environment
                         (DROPBRIDGE_AWS_PROFILE; otherwise the usual AWS_PROFILE and credentials apply)
  --name NAME            deployment name, lowercase (DROPBRIDGE_AWS_NAME, default: dropbridge)
  --region REGION        (DROPBRIDGE_AWS_REGION, then AWS_REGION, AWS_DEFAULT_REGION, the profile's region)
  --instance-type TYPE   (DROPBRIDGE_AWS_INSTANCE_TYPE, default: t4g.small; arm64 and x86_64 types both work)
  --disk-gb GB           root volume size, gp3, 8 to 16000; uploads live here (DROPBRIDGE_AWS_DISK_GB, default: 30)
  --version TAG          dropbridge image tag (DROPBRIDGE_AWS_VERSION, default: latest, which follows releases)
  --ssh-cidr CIDR|none   who may SSH in (DROPBRIDGE_AWS_SSH_CIDR, default: your current public address)
  --vpc-cidr CIDR        (DROPBRIDGE_AWS_VPC_CIDR, default: 10.77.0.0/24)
  --owner NAME           value of the Owner tag (DROPBRIDGE_AWS_OWNER, default: the name in your AWS identity)
  --ntfy                 generate a random ntfy.sh topic and print it at the end (DROPBRIDGE_AWS_NTFY=1)
  --notify-url URL       notification webhook (Slack, Discord, ntfy, JSON), set after boot. It is a secret, and an
                         option shows in the process list and shell history: prefer DROPBRIDGE_NOTIFY_URL
  --dry-run              check everything, print the plan, create nothing (DROPBRIDGE_AWS_DRY_RUN=1)
  -h, --help             this text
USAGE
}

LAUNCH_FLAGS="--profile --name --region --instance-type --disk-gb --version --ssh-cidr --vpc-cidr --owner --notify-url"
DRY=${DROPBRIDGE_AWS_DRY_RUN:-0}
while [ $# -gt 0 ]; do
  case $1 in
    -h | --help) usage; exit 0 ;;
    --dry-run) DRY=1; shift ;;
    --ntfy) export DROPBRIDGE_AWS_NTFY=1; shift ;;
    --*=*) apply_flag "${1%%=*}" "${1#*=}" "$LAUNCH_FLAGS"; shift ;;
    --*) [ $# -ge 2 ] || die "$1 needs a value"; apply_flag "$1" "$2" "$LAUNCH_FLAGS"; shift 2 ;;
    *) usage >&2; die "unknown argument: $1" ;;
  esac
done

need aws; need jq; need ssh; need curl; need openssl
config
whoami_aws

TYPE=${DROPBRIDGE_AWS_INSTANCE_TYPE:-t4g.small}
DISK=${DROPBRIDGE_AWS_DISK_GB:-30}
VERSION=${DROPBRIDGE_AWS_VERSION:-latest}
VPC_CIDR=${DROPBRIDGE_AWS_VPC_CIDR:-10.77.0.0/24}
cidr_re='^[0-9]{1,3}(\.[0-9]{1,3}){3}/[0-9]{1,2}$'
if ! [[ $DISK =~ ^[0-9]+$ ]] || ((DISK < 8 || DISK > 16000)); then die "DROPBRIDGE_AWS_DISK_GB must be a number from 8 to 16000"; fi
[[ $VERSION =~ ^[A-Za-z0-9._-]+$ ]] || die "DROPBRIDGE_AWS_VERSION may only contain letters, digits, dots, dashes and underscores"
[[ $VPC_CIDR =~ $cidr_re ]] || die "DROPBRIDGE_AWS_VPC_CIDR is not a CIDR like 10.77.0.0/24"
[[ $TYPE =~ ^[a-z0-9]+\.[a-z0-9]+$ ]] || die "DROPBRIDGE_AWS_INSTANCE_TYPE looks wrong: $TYPE"

NOTIFY_URL=${DROPBRIDGE_NOTIFY_URL:-}
if [ -n "$NOTIFY_URL" ] && ! [[ $NOTIFY_URL =~ ^https?://[^[:space:]\'\"]+$ ]]; then
  die "DROPBRIDGE_NOTIFY_URL must be an http(s) address without spaces or quotes"
fi

# Who may SSH in: an empty or failed lookup must never become "/32".
SSH_CIDR=${DROPBRIDGE_AWS_SSH_CIDR:-}
if [ -z "$SSH_CIDR" ]; then
  ip=
  for _ in 1 2 3; do
    ip=$(curl -fsS -m 8 https://checkip.amazonaws.com 2>/dev/null | tr -d '[:space:]' || true)
    [[ $ip =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] && break
    sleep 2
  done
  [[ $ip =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || die "could not detect your public address; set DROPBRIDGE_AWS_SSH_CIDR (a CIDR, or none)"
  SSH_CIDR=$ip/32
fi
[ "$SSH_CIDR" = none ] || [[ $SSH_CIDR =~ $cidr_re ]] || die "DROPBRIDGE_AWS_SSH_CIDR is neither a CIDR nor \"none\""

ARCHS=$(aws ec2 describe-instance-types --instance-types "$TYPE" --query 'InstanceTypes[0].ProcessorInfo.SupportedArchitectures' --output text 2>&1) ||
  die "instance type $TYPE is not available in $REGION"
case $ARCHS in
  *arm64*) AMI_ARCH=arm64 ;;
  *x86_64*) AMI_ARCH=x86_64 ;;
  *) die "instance type $TYPE has no arm64 or x86_64 architecture" ;;
esac
AMI=$(aws ssm get-parameter --name "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-$AMI_ARCH" --query Parameter.Value --output text 2>&1) ||
  die "cannot look up the Amazon Linux 2023 image for $AMI_ARCH in $REGION: $AMI"

CFPL=$(aws ec2 describe-managed-prefix-lists --filters Name=prefix-list-name,Values=com.amazonaws.global.cloudfront.origin-facing --query 'PrefixLists[0].PrefixListId' --output text 2>&1) ||
  die "cannot find CloudFront's origin-facing address list in $REGION: $CFPL"
[ -n "$CFPL" ] && [ "$CFPL" != None ] || die "CloudFront's origin-facing address list is not available in $REGION"

[ -z "$(aws ec2 describe-vpcs --filters "$(tagfilter)" --query 'Vpcs[].VpcId' --output text)" ] ||
  die "a deployment named \"$NAME\" already exists in $REGION. Remove it with teardown.sh, or pick another DROPBRIDGE_AWS_NAME"
[ -z "$(aws ec2 describe-key-pairs --filters "$(tagfilter)" --query 'KeyPairs[].KeyName' --output text 2>/dev/null || true)" ] ||
  die "a key pair for \"$NAME\" is left over from an earlier run: remove it with teardown.sh"
[ ! -e "$STATE_DIR/key.pem" ] || die "$STATE_DIR already holds a deployment's key: run teardown.sh first (or remove that directory)"

NOTIFY_PLAN=off
[ -n "$NOTIFY_URL" ] && NOTIFY_PLAN="from DROPBRIDGE_NOTIFY_URL (not shown)"
[ -z "$NOTIFY_URL" ] && [ "${DROPBRIDGE_AWS_NTFY:-0}" = 1 ] && NOTIFY_PLAN="a generated ntfy.sh topic"
cat <<PLAN
Plan for deployment "$NAME" in $REGION (account $ACCOUNT, as $OWNER):
  instance      $TYPE ($AMI_ARCH), Amazon Linux 2023, ${DISK} GB gp3, IMDSv2 only
  network       new VPC $VPC_CIDR with one public subnet; SSH from: $SSH_CIDR; port 80 only from CloudFront
  front         CloudFront distribution (HTTPS, AWS-managed certificate), origin protected by a secret header
  software      dropbridge:$VERSION and Caddy, run with docker
  notifications $NOTIFY_PLAN
  state dir     $STATE_DIR (key, admin token; mode 700)
  cost          roughly 0.5 to 1 USD a day for the default size, mostly the instance, the disk and the public IPv4 address
                (estimate only; see AWS pricing for your region and type)
PLAN
if [ "$DRY" = 1 ]; then
  say "dry run: checks passed, nothing was created"
  exit 0
fi

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
trap 'echo >&2; echo "launch failed. Anything that was created is tagged; remove it with: DROPBRIDGE_AWS_NAME=$NAME $here/teardown.sh" >&2' ERR

umask 077
mkdir -p "$STATE_DIR"
chmod 700 "$STATE_DIR"
STATE_ENV=$STATE_DIR/deployment.env
printf 'REGION=%s\nNAME=%s\n' "$REGION" "$NAME" >"$STATE_ENV"
save() { printf '%s=%s\n' "$1" "$2" >>"$STATE_ENV"; }

say "creating the key pair"
aws ec2 create-key-pair --key-name "dropbridge-$NAME" --tag-specifications "$(tagspec key-pair)" --query KeyMaterial --output text >"$STATE_DIR/key.pem"
chmod 600 "$STATE_DIR/key.pem"

say "creating the network"
VPC=$(aws ec2 create-vpc --cidr-block "$VPC_CIDR" --tag-specifications "$(tagspec vpc)" --query Vpc.VpcId --output text)
aws ec2 modify-vpc-attribute --vpc-id "$VPC" --enable-dns-hostnames
IGW=$(aws ec2 create-internet-gateway --tag-specifications "$(tagspec internet-gateway)" --query InternetGateway.InternetGatewayId --output text)
aws ec2 attach-internet-gateway --internet-gateway-id "$IGW" --vpc-id "$VPC"
SUBNET=$(aws ec2 create-subnet --vpc-id "$VPC" --cidr-block "$VPC_CIDR" --tag-specifications "$(tagspec subnet)" --query Subnet.SubnetId --output text)
RT=$(aws ec2 create-route-table --vpc-id "$VPC" --tag-specifications "$(tagspec route-table)" --query RouteTable.RouteTableId --output text)
aws ec2 create-route --route-table-id "$RT" --destination-cidr-block 0.0.0.0/0 --gateway-id "$IGW" >/dev/null
aws ec2 associate-route-table --route-table-id "$RT" --subnet-id "$SUBNET" >/dev/null
SG=$(aws ec2 create-security-group --group-name "dropbridge-$NAME" --description "dropbridge $NAME" --vpc-id "$VPC" --tag-specifications "$(tagspec security-group)" --query GroupId --output text)
save SG "$SG"
aws ec2 authorize-security-group-ingress --group-id "$SG" --ip-permissions \
  "IpProtocol=tcp,FromPort=80,ToPort=80,PrefixListIds=[{PrefixListId=$CFPL,Description=cloudfront-origin}]" >/dev/null
if [ "$SSH_CIDR" != none ]; then
  aws ec2 authorize-security-group-ingress --group-id "$SG" --ip-permissions \
    "IpProtocol=tcp,FromPort=22,ToPort=22,IpRanges=[{CidrIp=$SSH_CIDR,Description=dropbridge-admin-ssh}]" >/dev/null
fi

ORIGIN_SECRET=$(openssl rand -hex 24)
cat >"$TMP/userdata.sh" <<UD
#!/bin/bash
set -eux
dnf install -y docker
systemctl enable --now docker
mkdir -p /srv/dropbridge /srv/caddy
chown 65532:65532 /srv/dropbridge
cat > /srv/caddy/Caddyfile <<'CADDY'
{
  auto_https off
}
:80 {
  @direct {
    not header X-Origin-Verify $ORIGIN_SECRET
  }
  respond @direct 403
  reverse_proxy 127.0.0.1:8080 {
    header_up X-Forwarded-For {http.request.header.X-Forwarded-For}
  }
}
CADDY
docker run -d --name dropbridge --restart unless-stopped --network host --user 65532:65532 \\
  -v dropbridge-data:/data -v /srv/dropbridge:/shares \\
  ghcr.io/doccaz/dropbridge:$VERSION --public-addr=127.0.0.1:8080
docker run -d --name caddy --restart unless-stopped --network host \\
  -v /srv/caddy/Caddyfile:/etc/caddy/Caddyfile:ro caddy:2
UD

say "launching the instance"
IID=$(aws ec2 run-instances --image-id "$AMI" --instance-type "$TYPE" --key-name "dropbridge-$NAME" \
  --subnet-id "$SUBNET" --security-group-ids "$SG" --associate-public-ip-address \
  --block-device-mappings "DeviceName=/dev/xvda,Ebs={VolumeSize=$DISK,VolumeType=gp3,DeleteOnTermination=true}" \
  --metadata-options HttpTokens=required,HttpPutResponseHopLimit=1 \
  --user-data "file://$TMP/userdata.sh" \
  --tag-specifications "$(tagspec instance)" "$(tagspec volume)" \
  --query 'Instances[0].InstanceId' --output text)
save IID "$IID"
aws ec2 wait instance-running --instance-ids "$IID"

say "attaching an Elastic IP"
ALLOC=$(aws ec2 allocate-address --domain vpc --tag-specifications "$(tagspec elastic-ip)" --query AllocationId --output text)
EIP=$(aws ec2 describe-addresses --allocation-ids "$ALLOC" --query 'Addresses[0].PublicIp' --output text)
save ALLOC "$ALLOC"
aws ec2 associate-address --instance-id "$IID" --allocation-id "$ALLOC" >/dev/null
# The public DNS name's format differs between regions, so read it instead of building it.
HOST=
for _ in $(seq 1 30); do
  read -r cur_ip cur_dns < <(aws ec2 describe-instances --instance-ids "$IID" --query 'Reservations[0].Instances[0].[PublicIpAddress,PublicDnsName]' --output text)
  if [ "$cur_ip" = "$EIP" ] && [ -n "$cur_dns" ] && [ "$cur_dns" != None ]; then HOST=$cur_dns; break; fi
  sleep 4
done
[ -n "$HOST" ] || die "the instance never got a public DNS name"
save HOST "$HOST"

say "creating the CloudFront distribution (this takes a few minutes to deploy)"
CFG=$(jq -n --arg ref "$NAME-$(date +%s)" --arg comment "dropbridge:$NAME" --arg host "$HOST" --arg secret "$ORIGIN_SECRET" '{
  CallerReference: $ref, Comment: $comment, Enabled: true, HttpVersion: "http2", PriceClass: "PriceClass_100",
  Origins: {Quantity: 1, Items: [{Id: "ec2", DomainName: $host,
    CustomOriginConfig: {HTTPPort: 80, HTTPSPort: 443, OriginProtocolPolicy: "http-only", OriginReadTimeout: 60, OriginKeepaliveTimeout: 5},
    CustomHeaders: {Quantity: 1, Items: [{HeaderName: "X-Origin-Verify", HeaderValue: $secret}]}}]},
  DefaultCacheBehavior: {TargetOriginId: "ec2", ViewerProtocolPolicy: "redirect-to-https", Compress: false,
    AllowedMethods: {Quantity: 7, Items: ["GET","HEAD","OPTIONS","PUT","POST","PATCH","DELETE"], CachedMethods: {Quantity: 2, Items: ["GET","HEAD"]}},
    CachePolicyId: "4135ea2d-6df8-44a3-9df3-4b5a84be39ad", OriginRequestPolicyId: "216adef6-5c7f-47e4-b989-5492eafa07d3"}}')
BODY=$(jq -n --argjson cfg "$CFG" --arg name "$NAME" --arg owner "$OWNER" '{DistributionConfig: $cfg, Tags: {Items: [
  {Key: "dropbridge:deployment", Value: $name}, {Key: "Owner", Value: $owner}, {Key: "dropbridge:managed-by", Value: "deploy/aws"}]}}')
read -r DIST CFDOMAIN < <(aws cloudfront create-distribution-with-tags --distribution-config-with-tags "$BODY" --query 'Distribution.[Id,DomainName]' --output text)
save DIST "$DIST"
save CFDOMAIN "$CFDOMAIN"
aws cloudfront wait distribution-deployed --id "$DIST"

say "waiting for dropbridge to start"
ssh_opts
READY=0
for _ in $(seq 1 60); do
  if ssh "${SSH_OPTS[@]}" "ec2-user@$HOST" 'sudo docker logs dropbridge 2>&1 | grep -q "Admin token"' 2>/dev/null; then READY=1; break; fi
  sleep 10
done
[ "$READY" = 1 ] || die "dropbridge did not come up in time (ssh -i $STATE_DIR/key.pem ec2-user@$HOST, then: sudo cloud-init status; sudo docker logs dropbridge)"
[ "$SSH_CIDR" != none ] || die "internal error: cannot finish setup without SSH; use a CIDR for DROPBRIDGE_AWS_SSH_CIDR"

TOKEN=$(ssh "${SSH_OPTS[@]}" "ec2-user@$HOST" 'sudo docker logs dropbridge 2>&1 | grep -A2 "Admin token"' | awk 'NF==1 && length($1)>=20 {print $1}' | tail -1)
[ -n "$TOKEN" ] || die "could not read the admin token from the container's log"
printf '%s\n' "$TOKEN" >"$STATE_DIR/admin-token"

NTFY_GENERATED=0
if [ -z "$NOTIFY_URL" ] && [ "${DROPBRIDGE_AWS_NTFY:-0}" = 1 ]; then
  NOTIFY_URL="https://ntfy.sh/dropbridge-$(openssl rand -hex 16)"
  NTFY_GENERATED=1
fi
if [ -n "$NOTIFY_URL" ]; then printf '%s\n' "$NOTIFY_URL" >"$STATE_DIR/notify-url"; fi

say "configuring dropbridge"
PUBLIC_BODY=$(jq -n --arg u "https://$CFDOMAIN" '{url: $u}')
NOTIFY_BODY=$(jq -n --arg u "$NOTIFY_URL" '{url: $u, format: "auto"}')
NOTIFY_CALL=
if [ -n "$NOTIFY_URL" ]; then NOTIFY_CALL="api notify '$NOTIFY_BODY'"; fi
# The token and addresses travel on stdin, not on the ssh command line. The heredoc is deliberately unquoted: the
# local values are filled in here, and the escaped \$ ones are evaluated on the instance.
# shellcheck disable=SC2087
ssh "${SSH_OPTS[@]}" "ec2-user@$HOST" 'sudo bash -s' <<REMOTE
set -e
api() { curl -fsS -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' -d "\$2" "http://127.0.0.1:8081/api/\$1" >/dev/null; }
api public-url '$PUBLIC_BODY'
$NOTIFY_CALL
REMOTE

say "checking the public address"
OK=0
for _ in $(seq 1 12); do
  if [ "$(curl -fsS -m 15 "https://$CFDOMAIN/healthz" 2>/dev/null || true)" = ok ]; then OK=1; break; fi
  sleep 5
done
[ "$OK" = 1 ] || die "https://$CFDOMAIN/healthz did not answer ok"

trap - ERR
NOTIFY_LINE=
if [ "$NTFY_GENERATED" = 1 ]; then
  # The admin page never shows the address again, so this is the one place to read it.
  NOTIFY_LINE="  ntfy topic       $NOTIFY_URL
                   Subscribe in the ntfy app: topic ${NOTIFY_URL##*/} on ntfy.sh. Also saved in $STATE_DIR/notify-url"
elif [ -n "$NOTIFY_URL" ]; then
  NOTIFY_LINE="  Notifications    address saved in $STATE_DIR/notify-url"
fi
# The commands to use later need the same options as this launch: a non-default name, and the profile.
OPTS="--name $NAME --region $REGION"
if [ -n "${DROPBRIDGE_AWS_PROFILE:-}" ]; then OPTS="--profile $DROPBRIDGE_AWS_PROFILE $OPTS"; fi
cat <<DONE

dropbridge "$NAME" is up.
  Public address   https://$CFDOMAIN   (links are built from it)
  Admin            $here/admin.sh $OPTS
                   (opens an SSH tunnel; then browse to http://localhost:8081)
  Admin token      cat $STATE_DIR/admin-token
$NOTIFY_LINE
  Tear it down     $here/teardown.sh $OPTS
DONE
