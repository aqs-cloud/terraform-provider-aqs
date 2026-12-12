# A small stack for checking the Box resources against a real AQS Cloud
# account: one box project, the smallest VM, a 1 GiB volume attached to it and
# SSH published on a public port. Run it with a locally built provider (see
# the README), then destroy it.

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

variable "image_id" {
  type        = string
  default     = null
  description = "Image to boot. The first image AQS Cloud lists is used when null."
}

variable "ssh_public_key" {
  type        = string
  description = "Public SSH key allowed to log in."
}

resource "aqs_project" "smoke" {
  name      = "tf-smoke-box"
  region_id = var.region_id
  type      = "box"
}

data "aqs_box_images" "all" {
  project_id = aqs_project.smoke.id
}

locals {
  image = var.image_id != null ? one([for i in data.aqs_box_images.all.images : i if i.id == var.image_id]) : data.aqs_box_images.all.images[0]
}

resource "aqs_box" "smoke" {
  project_id    = aqs_project.smoke.id
  name          = "tf-smoke-vm"
  image_id      = local.image.id
  vcpus         = 1
  memory_mib    = 1024
  root_disk_gib = local.image.minimum_disk_gib
  ssh_keys      = [var.ssh_public_key]
}

resource "aqs_box_volume" "smoke" {
  project_id = aqs_project.smoke.id
  name       = "tf-smoke-disk"
  size_gib   = 1
  box_id     = aqs_box.smoke.id
}

resource "aqs_box_port_mapping" "ssh" {
  project_id = aqs_project.smoke.id
  box_id     = aqs_box.smoke.id
  protocol   = "tcp"
  guest_port = 22
}

output "images" {
  value = data.aqs_box_images.all.images[*].id
}

output "box" {
  value = {
    id         = aqs_box.smoke.id
    status     = aqs_box.smoke.status
    private_ip = aqs_box.smoke.private_ipv4
    ssh        = "ssh -p ${aqs_box_port_mapping.ssh.public_port} ${coalesce(local.image.default_user, "root")}@${aqs_box_port_mapping.ssh.public_ip}"
  }
}
