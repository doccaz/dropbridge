#!/usr/bin/env bash
# Tests for deploy/aws with a stand-in AWS CLI (no account needed). Run: deploy/aws/test/test.sh
set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
aws_dir=$(dirname "$here")
fails=0
pass() { echo "ok   $1"; }
fail() { echo "FAIL $1"; fails=$((fails + 1)); }
check() { local name=$1; shift; if "$@"; then pass "$name"; else fail "$name"; fi; }

W=$(mktemp -d)
trap 'rm -rf "$W"' EXIT
export PATH="$here:$PATH"
export HOME=$W/home XDG_STATE_HOME=$W/state STUB_LOG=$W/log STUB_INV=$W/inv
mkdir -p "$HOME"
unset AWS_PROFILE AWS_REGION AWS_DEFAULT_REGION DROPBRIDGE_AWS_NAME DROPBRIDGE_AWS_REGION DROPBRIDGE_NOTIFY_URL

reset() { : >"$STUB_LOG"; cat >"$STUB_INV"; }
mutating='(create|delete|run|allocate|associate|authorize|revoke|terminate|release|attach|detach|modify|update)-'
touched() { grep -E " (--[a-z-]+ )?$1( |$)" "$STUB_LOG" | grep -E "$mutating|terminate|release|delete" >/dev/null; }

# --- launch.sh --------------------------------------------------------------------------------------------------
reset </dev/null
out=$("$aws_dir/launch.sh" --dry-run 2>&1); rc=$?
check "dry run succeeds and prints the plan" bash -c '[ "$1" = 0 ] && grep -q "Plan for deployment \"dropbridge\" in eu-test-1" <<<"$2" && grep -q "nothing was created" <<<"$2"' _ "$rc" "$out"
check "dry run makes no change in AWS" bash -c '! grep -E "'"$mutating"'" "$1"' _ "$STUB_LOG"
check "dry run writes no state" test ! -e "$XDG_STATE_HOME/dropbridge-aws"
check "region comes from the profile, not from the script" grep -q "eu-test-1" <<<"$out"

reset <<<"vpc vpc-existing dropbridge"
out=$("$aws_dir/launch.sh" --dry-run 2>&1); rc=$?
check "an existing deployment of the same name is refused" bash -c '[ "$1" != 0 ] && grep -q "already exists" <<<"$2"' _ "$rc" "$out"
reset <<<"vpc vpc-other beta"
"$aws_dir/launch.sh" --dry-run >/dev/null 2>&1; check "a deployment of another name does not block it" test $? = 0

for bad in "DROPBRIDGE_AWS_DISK_GB=abc" "DROPBRIDGE_AWS_DISK_GB=4" "DROPBRIDGE_AWS_SSH_CIDR=banana" "DROPBRIDGE_AWS_NAME=Bad_Name" "DROPBRIDGE_AWS_VERSION=a;b" "DROPBRIDGE_NOTIFY_URL=http://x/'y"; do
  reset </dev/null
  env "$bad" "$aws_dir/launch.sh" --dry-run >/dev/null 2>&1; check "rejects $bad" test $? != 0
done
reset </dev/null
out=$(DROPBRIDGE_AWS_REGION=us-test-9 DROPBRIDGE_AWS_NAME=other DROPBRIDGE_AWS_SSH_CIDR=none "$aws_dir/launch.sh" --dry-run 2>&1)
check "settings are read from the environment" bash -c 'grep -q "\"other\" in us-test-9" <<<"$1" && grep -q "SSH from: none" <<<"$1"' _ "$out"

# --- command-line options ---------------------------------------------------------------------------------------
reset </dev/null
out=$("$aws_dir/launch.sh" --dry-run --disk-gb 120 --instance-type m7i.large --name acme --region us-test-9 --ssh-cidr 198.51.100.0/24 --version 0.9.0 2>&1)
check "options set the plan" bash -c 'grep -q "m7i.large" <<<"$1" && grep -q "120 GB" <<<"$1" && grep -q "\"acme\" in us-test-9" <<<"$1" && grep -q "SSH from: 198.51.100.0/24" <<<"$1" && grep -q "dropbridge:0.9.0" <<<"$1"' _ "$out"
out=$(DROPBRIDGE_AWS_DISK_GB=50 "$aws_dir/launch.sh" --dry-run --disk-gb=75 2>&1)
check "an option wins over its environment variable (and --flag=value works)" grep -q "75 GB" <<<"$out"
out=$(DROPBRIDGE_AWS_DISK_GB=50 "$aws_dir/launch.sh" --dry-run 2>&1)
check "the environment variable still works without the option" grep -q "50 GB" <<<"$out"
out=$("$aws_dir/launch.sh" --dry-run --ntfy 2>&1)
check "--ntfy is accepted" grep -q "a generated ntfy.sh topic" <<<"$out"
for bad in "--disk-gb abc" "--disk-gb" "--no-such-flag x" "--region" "stray-word" "--name Bad_Name"; do
  reset </dev/null
  # shellcheck disable=SC2086
  "$aws_dir/launch.sh" --dry-run $bad >/dev/null 2>&1; check "rejects: launch.sh $bad" test $? != 0
done
"$aws_dir/launch.sh" --help 2>&1 | grep -q -- "--disk-gb"; check "--help lists the options" test $? = 0
check "--help changes nothing in AWS" bash -c '! grep -E "'"$mutating"'" "$1"' _ "$STUB_LOG"

reset </dev/null
AWS_ACCESS_KEY_ID=stale AWS_SECRET_ACCESS_KEY=stale AWS_SESSION_TOKEN=stale "$aws_dir/launch.sh" --dry-run --profile myprofile >/dev/null 2>"$W/err"
check "--profile is used and beats stale credentials in the environment" bash -c 'grep -q "|myprofile|\]" "$1" && ! grep -q "keys" "$1" && grep -q "ignoring the AWS_ACCESS_KEY_ID" "$2"' _ "$STUB_LOG" "$W/err"
reset </dev/null
AWS_ACCESS_KEY_ID=stale "$aws_dir/launch.sh" --dry-run >/dev/null 2>&1
check "without --profile the environment is left alone" grep -q "|keys\]" "$STUB_LOG"
out=$("$aws_dir/launch.sh" --dry-run --name B3 2>&1); rc=$?
check "an uppercase name is refused with a helpful suggestion" bash -c '[ "$1" != 0 ] && grep -q "for example \"b3\"" <<<"$2" && grep -q -- "--name" <<<"$2"' _ "$rc" "$out"
"$aws_dir/teardown.sh" --profile p --name nosuch --list >/dev/null 2>&1; check "teardown accepts --profile" test $? = 0

# --- teardown.sh ------------------------------------------------------------------------------------------------
shared() {
  cat <<'INV'
vpc vpc-a alpha
subnet subnet-a alpha
rt rt-a alpha
igw igw-a alpha vpc-a
sg sg-a alpha
key dropbridge-alpha alpha
eip eipalloc-a alpha
instance i-a alpha
instance i-dead alpha terminated
cf CF-A alpha
cf CF-MISMATCH alpha beta
vpc vpc-b beta
subnet subnet-b beta
rt rt-b beta
igw igw-b beta vpc-b
sg sg-b beta
key dropbridge-beta beta
eip eipalloc-b beta
instance i-b beta
cf CF-B beta
INV
}
reset < <(shared)
out=$(DROPBRIDGE_AWS_NAME=alpha "$aws_dir/teardown.sh" --yes 2>&1); rc=$?
check "teardown of alpha succeeds" test "$rc" = 0
for id in vpc-a subnet-a rt-a igw-a sg-a dropbridge-alpha eipalloc-a i-a CF-A; do check "alpha's $id is deleted" bash -c '! grep -q " $1 " "$2"' _ "$id" "$STUB_INV"; done
for id in vpc-b subnet-b rt-b igw-b sg-b dropbridge-beta eipalloc-b i-b CF-B; do check "beta's $id is left alone" grep -q " $id " "$STUB_INV"; done
check "no mutating call names a beta resource" bash -c '! grep -E "'"$mutating"'" "$1" | grep -E "(vpc-b|subnet-b|rt-b|igw-b|sg-b|dropbridge-beta|eipalloc-b|i-b|CF-B)( |$)"' _ "$STUB_LOG"
check "a terminated instance is not touched" bash -c '! grep -q "i-dead" <(grep -E "terminate|wait" "$1")' _ "$STUB_LOG"
check "a CloudFront distribution with another tag is skipped" bash -c 'grep -q " CF-MISMATCH " "$1" && ! grep -q "CF-MISMATCH" <(grep -E "update-distribution|delete-distribution" "$2")' _ "$STUB_INV" "$STUB_LOG"
check "CloudFront is disabled before it is deleted" bash -c 'a=$(grep -n "update-distribution" "$1" | head -1 | cut -d: -f1); b=$(grep -n "delete-distribution" "$1" | head -1 | cut -d: -f1); [ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ]' _ "$STUB_LOG"
check "the instance goes before the network" bash -c 'a=$(grep -n "terminate-instances" "$1" | head -1 | cut -d: -f1); b=$(grep -n "delete-vpc" "$1" | head -1 | cut -d: -f1); [ "$a" -lt "$b" ]' _ "$STUB_LOG"

reset < <(shared)
"$aws_dir/teardown.sh" --name alpha --region us-test-9 --yes >/dev/null 2>&1
check "teardown takes --name and --region as options" bash -c '! grep -q " vpc-a " "$1" && grep -q " vpc-b " "$1" && grep -q "^\[us-test-9|" "$2"' _ "$STUB_INV" "$STUB_LOG"
"$aws_dir/teardown.sh" --name=nosuch --list >/dev/null 2>&1; check "teardown --name=VALUE works" test $? = 0
for bad in "--bogus" "--name" "stray"; do "$aws_dir/teardown.sh" $bad >/dev/null 2>&1; check "teardown rejects: $bad" test $? != 0; done
reset < <(shared)
DROPBRIDGE_AWS_NAME=alpha "$aws_dir/teardown.sh" </dev/null >/dev/null 2>&1; rc=$?
check "without a terminal and without --yes nothing is deleted" bash -c '[ "$1" != 0 ] && ! grep -E "'"$mutating"'" "$2"' _ "$rc" "$STUB_LOG"
reset < <(shared)
DROPBRIDGE_AWS_NAME=alpha "$aws_dir/teardown.sh" --list >/dev/null 2>&1
check "--list deletes nothing" bash -c '! grep -E "'"$mutating"'" "$1"' _ "$STUB_LOG"
reset < <(shared)
out=$(DROPBRIDGE_AWS_NAME=gamma "$aws_dir/teardown.sh" --yes 2>&1); rc=$?
check "an unknown deployment finds nothing and deletes nothing" bash -c '[ "$1" = 0 ] && grep -q "nothing found" <<<"$2" && ! grep -E "'"$mutating"'" "$3"' _ "$rc" "$out" "$STUB_LOG"

# The test above must fail if the deployment filter is dropped (this is what protects other people's resources).
sed 's/--filters "\$TF" //; s/--filters "\$TF"//' "$aws_dir/teardown.sh" >"$aws_dir/.teardown-nofilter.sh"
chmod +x "$aws_dir/.teardown-nofilter.sh"
reset < <(shared)
DROPBRIDGE_AWS_NAME=alpha "$aws_dir/.teardown-nofilter.sh" --yes >/dev/null 2>&1
rm -f "$aws_dir/.teardown-nofilter.sh"
check "meta: without the tag filter the test would catch beta being deleted" bash -c '! grep -q " vpc-b " "$1"' _ "$STUB_INV"

echo
if [ "$fails" = 0 ]; then echo "all passed"; else echo "$fails failed"; exit 1; fi
