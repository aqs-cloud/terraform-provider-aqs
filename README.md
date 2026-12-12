# Terraform provider for AQS Cloud

Manage [AQS Cloud](https://aqscloud.online) with Terraform: projects, containers and their public addresses, load balancers, Boxes (virtual machines) with their firewalls and gateways, volumes, object storage, custom domains, managed databases and realtime servers. It uses the same [REST API](https://aqscloud.online/docs/api/) as the dashboard and the `aqs` CLI.

```hcl
terraform {
  required_providers {
    aqs = {
      source = "aqs-cloud/aqs"
    }
  }
}

provider "aqs" {} # reads the token from AQS_TOKEN

resource "aqs_global_project" "shop" {
  name = "shop"
}

resource "aqs_project" "shop" {
  global_project_id = aqs_global_project.shop.id
  region_id         = "reg_kgl1"
}

resource "aqs_container" "web" {
  project_id = aqs_project.shop.id
  name       = "web"
  image      = "nginx:1.29"
  ports      = [{ protocol = "http", container_port = 80 }]
}
```

## What it manages

| Resource | What it is |
|---|---|
| `aqs_global_project` | A global project: one project across every region |
| `aqs_project` | A regional project, in a global project (`global_project_id`) or classic |
| `aqs_project_env` | The environment variables shared by a project's containers |
| `aqs_volume` | A persistent volume |
| `aqs_container` | A container running a ready-made image |
| `aqs_domain` | A custom domain and its verification record |
| `aqs_database_instance` | A managed PostgreSQL, MySQL or libSQL server |
| `aqs_database_user` | A user of a managed database |
| `aqs_box` | A Box: a virtual machine |
| `aqs_box_volume` | An extra disk for Boxes, optionally attached to one |
| `aqs_box_port_mapping` | A Box port published on a public address |
| `aqs_box_firewall` | The firewall of a Box |
| `aqs_box_gateway` | A public HTTPS address in front of a Box port |
| `aqs_container_endpoint` | A public address for a container port |
| `aqs_container_domain` | One of your own domains routed to a container |
| `aqs_load_balancer` | A load balancer over containers |
| `aqs_load_balancer_domain` | A public hostname for a load balancer |
| `aqs_storage_bucket` | An object storage bucket |
| `aqs_storage_access_key` | An S3 access key for buckets |
| `aqs_storage_api_key` | A key for the storage HTTP API |
| `aqs_realtime_server` | A managed realtime (WebSocket) server |
| `aqs_realtime_app` | An app on a realtime server |

Data sources: `aqs_regions`, `aqs_global_project`, `aqs_project` and `aqs_box_images`.

Actions (Terraform 1.14 or later), for one-off operations: `aqs_box_reboot` reboots a Box, and `aqs_managed_instance_upgrade` moves a database or realtime server to the newest release of its version.

Everything is documented in [`docs/`](docs), with examples in [`examples/`](examples).

## Authentication

Create an API token in the AQS Cloud dashboard and export it:

```sh
export AQS_TOKEN=...
```

You can also set `token` in the `provider` block. `AQS_API_URL` (or `api_url`) points the provider at another API host.

## Not covered yet

- Deploying from source code. `aqs_container` runs an image that already exists; build and deploy from source with the `aqs` CLI.
- Changing a container's name, ports or volume mounts in place. These replace the container. (A new `image` is rolled out on the same container.)
- Moving a database to another major version: AQS Cloud has no API for it. `aqs_managed_instance_upgrade` only applies newer releases of the same version.
- Stream servers. The API has them, but they were not available on the account this provider was tested with, so they are left out rather than shipped untested.
- Static IPs and extra network interfaces for Boxes. The API can only show and detach a static IP, and it refuses a second interface on a Box.
- Your own domain on a load balancer (it gets hostnames on AQS Cloud's domain), and the finer settings of load balancers, gateways and realtime apps: caching rules, extra routes, rate limits, webhooks and extra keys. The provider leaves those as the dashboard set them.
- Databases inside an instance, mail, web analytics and VPN networks.

## Developing

Requires Go and Terraform (tested with 1.17).

```sh
make build   # builds ./terraform-provider-aqs
make test    # acceptance tests against the built-in fake API (internal/fakeapi)
make docs    # regenerates docs/ from the schemas and examples/
make test-live  # the same checks against the real API; needs AQS_TOKEN
```

`make test` runs real Terraform against an in-memory copy of the API, so it needs no account and creates nothing. `make test-live` runs against the real API: it creates small containers, virtual machines, a database, a realtime server, a load balancer and a bucket on your account, and destroys them. A full run costs about a cent.

To try a local build against a real account, tell Terraform to use it. Put this in a file such as `~/aqs-dev.tfrc`, with the path of this folder:

```hcl
provider_installation {
  dev_overrides {
    "aqs-cloud/aqs" = "/path/to/terraform-provider-aqs"
  }
  direct {}
}
```

Then, with `AQS_TOKEN` set:

```sh
export TF_CLI_CONFIG_FILE=~/aqs-dev.tfrc
cd examples/smoke
terraform apply     # one project, a 1 GB volume and a small nginx container
terraform destroy
```

`examples/smoke-box` does the same for Boxes: a box project, the smallest VM, a 1 GiB volume and SSH on a public port. It needs `-var ssh_public_key="$(cat ~/.ssh/id_ed25519.pub)"`.

With `dev_overrides`, skip `terraform init`.

## Releasing

Add the changes to `CHANGELOG.md`, then push a version tag:

```sh
git tag -s v0.2.0 -m v0.2.0
git push origin v0.2.0
```

The `Release` workflow builds the provider for every platform, signs the checksums with the key in the `GPG_PRIVATE_KEY` and `PASSPHRASE` repository secrets and publishes a GitHub release, which the [Terraform Registry](https://registry.terraform.io/providers/aqs-cloud/aqs/latest) picks up within a few minutes. The registry keeps the documentation of each version as it was released: run `make docs` and commit `docs/` before tagging.

## License

[Mozilla Public License 2.0](LICENSE).
