resource "aqs_project" "vms" {
  name      = "vms"
  region_id = "reg_kgl1"
  type      = "box"
}

resource "aqs_box" "web" {
  project_id    = aqs_project.vms.id
  name          = "web"
  image_id      = "ubuntu-24.04" # from the aqs_box_images data source
  vcpus         = 2
  memory_mib    = 2048
  root_disk_gib = 20
  ssh_keys      = [file("~/.ssh/id_ed25519.pub")]
}

output "web_private_ip" {
  value = aqs_box.web.private_ipv4
}
