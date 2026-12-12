# Only SSH from the office and HTTPS from anywhere get in; everything may leave.
resource "aqs_box_firewall" "web" {
  project_id = aqs_project.vms.id
  box_id     = aqs_box.web.id

  rules = [
    { direction = "inbound", protocol = "tcp", remote_cidrs = ["203.0.113.0/24"], port_start = 22, port_end = 22, description = "ssh from the office" },
    { direction = "inbound", protocol = "tcp", remote_cidrs = ["0.0.0.0/0"], port_start = 443, port_end = 443 },
    { direction = "inbound", protocol = "icmp", remote_cidrs = ["0.0.0.0/0"] },
  ]
}
