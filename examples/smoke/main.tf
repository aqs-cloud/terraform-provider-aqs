# A small, cheap stack for checking the provider against a real AQS Cloud
# account: one project, one 1 GB volume and one small nginx container.
# Run it with a locally built provider (see the README), then destroy it.

terraform {
  required_providers {
    aqs = {
      source = "aqs-cloud/aqs"
    }
  }
}

provider "aqs" {}

variable "region_id" {
  type        = string
  default     = "reg_kgl1"
  description = "Region to create the project in."
}

data "aqs_regions" "all" {}

resource "aqs_project" "smoke" {
  name      = "tf-smoke"
  region_id = var.region_id
}

resource "aqs_project_env" "smoke" {
  project_id = aqs_project.smoke.id
  variables  = { TF_SMOKE = "1" }
}

resource "aqs_volume" "smoke" {
  project_id = aqs_project.smoke.id
  name       = "tf-smoke-data"
  size_gb    = 1
}

resource "aqs_container" "smoke" {
  project_id = aqs_project.smoke.id
  name       = "tf-smoke-web"
  image      = "nginx:1.29-alpine"
  cpu        = 0.1
  memory_mb  = 128
  storage_gb = 1

  env        = { GREETING = "hello" }
  secret_env = { TOKEN = "not-a-real-secret" }

  ports   = [{ protocol = "http", container_port = 80 }]
  volumes = [{ volume_id = aqs_volume.smoke.id, mount_path = "/data" }]
}

output "regions" {
  value = data.aqs_regions.all.regions[*].id
}

output "container" {
  value = {
    id       = aqs_container.smoke.id
    status   = aqs_container.smoke.status
    hostname = aqs_container.smoke.internal_hostname
  }
}
