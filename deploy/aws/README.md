# dropbridge on AWS (temporary deployments)

Scripts that launch dropbridge on one EC2 instance and remove it again. They are meant for a **temporary** exchange: a
customer has to send you files this week, and the address should disappear afterwards. For something permanent, use the
[Helm chart](../helm/dropbridge) or the [compose file](../compose/compose.yaml).

```
deploy/aws/launch.sh --dry-run   # checks your credentials and settings, prints the plan, creates nothing
deploy/aws/launch.sh             # about 10 minutes, most of it CloudFront deploying
deploy/aws/admin.sh              # opens the admin page on http://localhost:8081
deploy/aws/teardown.sh           # shows what it found, asks you to type the name, deletes it
```

You need the AWS CLI, `jq`, `ssh`, `curl` and `openssl`, and working AWS credentials. The simplest way is a profile:
`aws sso login --profile myprofile`, then pass `--profile myprofile` to the scripts. An explicit `--profile` wins over any
`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` and `AWS_SESSION_TOKEN` left in your environment (the AWS CLI would otherwise
prefer those, even when they are expired). Without `--profile` the usual AWS CLI rules apply (`AWS_PROFILE`, environment keys,
the default profile). Nothing in the scripts is specific to an account or a region.

## What it builds

- **A new VPC** with one public subnet, so nothing of yours is reused and everything can be deleted cleanly.
- **One instance**: Amazon Linux 2023, `t4g.small` by default (any arm64 or x86_64 type works), a 30 GB gp3 disk (uploads
  live there), IMDSv2 only, running the dropbridge image and [Caddy](https://caddyserver.com) with docker.
- **An Elastic IP**, so the address survives a stop and start.
- **A CloudFront distribution**: this is what customers talk to. It gives you `https://<id>.cloudfront.net` with a
  certificate AWS manages, so you do not need a domain. (Let's Encrypt refuses to issue certificates for
  `*.compute.amazonaws.com` names, which is why the instance cannot do HTTPS by itself.)
- **A security group** that allows port 80 only from CloudFront's address list, and SSH only from your address.

The public address is set in dropbridge after it starts, so the links the admin page builds are right from the first one.

## Settings

All optional. Each setting is a command-line option and an environment variable; the option wins, and the variable is
the default. `launch.sh --help` lists the options, for example:

    deploy/aws/launch.sh --profile myprofile --name acme --region eu-west-1 --instance-type m7i.large --disk-gb 200 --ntfy

`teardown.sh` takes `--profile`, `--name` and `--region`; `admin.sh` takes `--profile`, `--name`, `--region` and `--admin-port`.

| Variable (option) | Default | |
| --- | --- | --- |
| `DROPBRIDGE_AWS_PROFILE` (`--profile`) | the AWS CLI's usual choice | AWS CLI profile; see above. |
| `DROPBRIDGE_AWS_NAME` (`--name`) | `dropbridge` | Deployment name (lowercase, digits, dashes). Every resource is tagged `dropbridge:deployment=<name>`, and the scripts act only on that tag. Use different names to run several deployments. |
| `DROPBRIDGE_AWS_REGION` (`--region`) | `AWS_REGION`, `AWS_DEFAULT_REGION`, or the profile's region | |
| `DROPBRIDGE_AWS_INSTANCE_TYPE` (`--instance-type`) | `t4g.small` | |
| `DROPBRIDGE_AWS_DISK_GB` (`--disk-gb`) | `30` | Root volume, 8 to 16000. |
| `DROPBRIDGE_AWS_VERSION` (`--version`) | `latest` | dropbridge image tag; `latest` follows releases, `0.9.0` pins one. |
| `DROPBRIDGE_AWS_VPC_CIDR` (`--vpc-cidr`) | `10.77.0.0/24` | |
| `DROPBRIDGE_AWS_SSH_CIDR` (`--ssh-cidr`) | your current public address | A CIDR, or `none`. `launch.sh` needs SSH to finish the setup, so `none` is for later: `admin.sh` opens it again for your address. |
| `DROPBRIDGE_AWS_OWNER` (`--owner`) | the name in your AWS identity | Value of the `Owner` tag. |
| `DROPBRIDGE_NOTIFY_URL` (`--notify-url`) | none | Notification webhook (Slack, Discord, ntfy, JSON), configured after boot through the admin API. |
| `DROPBRIDGE_AWS_NTFY` (`--ntfy`) | `0` | `1` generates a random [ntfy.sh](https://ntfy.sh) topic instead. `launch.sh` prints it at the end (the admin page never shows it again); subscribe to it in the ntfy app. |
| `DROPBRIDGE_AWS_DRY_RUN` (`--dry-run`) | `0` | Same as `--dry-run`. |
| `DROPBRIDGE_AWS_ADMIN_PORT` (`--admin-port`) | `8081` | Local port used by `admin.sh`. |

The webhook address is a secret: an option such as `--notify-url` shows in the process list and your shell history, so prefer the `DROPBRIDGE_NOTIFY_URL` variable for that one.

## Where things are kept

Keys and tokens are **never written inside the repository**. Each deployment has a directory
`${XDG_STATE_HOME:-~/.local/state}/dropbridge-aws/<name>/` (mode 700) with:

- `key.pem`: the SSH key of the instance,
- `admin-token`: the dropbridge admin token (printed once by dropbridge; the script stores it for you),
- `notify-url`: the webhook address, if you set or generated one,
- `deployment.env`: ids used by `admin.sh` (no secrets).

`teardown.sh` finds the resources by tag, so it works from another machine or after a failed launch. It removes the state
directory only when everything is gone.

## Opening the admin page

`admin.sh` updates the security group's SSH rule to your current public address (it changes when you move networks) and opens
an SSH tunnel; then browse to `http://localhost:8081` and sign in with the token in `admin-token`. The admin page is never
exposed to the internet: dropbridge listens for it on the instance's loopback only.

## Security notes

- **The origin only answers CloudFront.** Port 80 accepts CloudFront's address list, which any CloudFront customer shares,
  so Caddy also requires a secret header (`X-Origin-Verify`) that your distribution adds. The secret is in the instance's
  user-data, which anyone in the account who may read instance attributes can see. The notification address is not: it is
  set over SSH after boot.
- **CloudFront talks to the instance over plain HTTP**, across AWS's network. Customers' connections to CloudFront are HTTPS.
  If that is not acceptable, use the Helm chart or put your own domain and certificate in front.
- **The admin token and the webhook address are secrets** stored in the instance's database in plain text.
- **Costs**: the instance, its disk, the public IPv4 address and CloudFront data transfer. Roughly 0.5 to 1 USD a day for the
  defaults; check AWS pricing for your region. `teardown.sh` stops all of it.
- **Customers' uploads are on the instance's disk** and are deleted with it. Copy what you need first.
- **Large uploads work through CloudFront**: dropbridge's 16 MiB chunks stay well inside its limits (tested with a 40 MiB file sent as three chunks, four in parallel, and downloaded back with an identical SHA-256). The activity log records the customer's real address, not CloudFront's.

## What the credentials need to be allowed to do

`sts:GetCallerIdentity`, `ssm:GetParameter` (the public Amazon Linux image parameter), and in EC2: create, describe and delete
for VPCs, subnets, route tables, internet gateways, security groups and their rules, key pairs, addresses and instances
(plus `ec2:CreateTags` and `ec2:RunInstances`), and in CloudFront: `CreateDistributionWithTags`, `GetDistribution`,
`GetDistributionConfig`, `UpdateDistribution`, `DeleteDistribution`, `ListDistributions`, `ListTagsForResource`. No IAM
permissions are needed. The AWS-managed `PowerUserAccess` policy covers all of it.

## Troubleshooting

- `launch.sh` prints the command to clean up when it fails halfway: `DROPBRIDGE_AWS_NAME=<name> teardown.sh`.
- "dropbridge did not come up in time": log in (`ssh -i <state dir>/key.pem ec2-user@<host>`) and look at
  `sudo cloud-init status` and `sudo docker logs dropbridge`.
- A deployment of the same name already exists: remove it with `teardown.sh`, or choose another `DROPBRIDGE_AWS_NAME`.

## Tests

`deploy/aws/test/test.sh` runs the scripts against a stand-in AWS CLI (no account needed): the dry run changes nothing, the
settings are validated, and `teardown.sh` deletes exactly one deployment's resources and leaves another's alone, skips
terminated instances, and refuses to run unattended without `--yes`. CI runs it with `shellcheck` on every change.
