# https://shop-admin.box.<region>.aqscloud.online in front of port 8080 of a Box.
resource "aqs_box_gateway" "web" {
  project_id = aqs_project.vms.id
  name       = "shop-admin"
  subdomain  = "shop-admin"
  box_id     = aqs_box.web.id
  port       = 8080
}

output "url" {
  value = aqs_box_gateway.web.url
}
