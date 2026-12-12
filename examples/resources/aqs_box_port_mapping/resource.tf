# Publish SSH on a public address.
resource "aqs_box_port_mapping" "ssh" {
  project_id = aqs_project.vms.id
  box_id     = aqs_box.web.id
  protocol   = "tcp"
  guest_port = 22
}

output "ssh_command" {
  value = "ssh -p ${aqs_box_port_mapping.ssh.public_port} ubuntu@${aqs_box_port_mapping.ssh.public_ip}"
}
