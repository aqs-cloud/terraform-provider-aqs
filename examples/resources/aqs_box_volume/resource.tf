resource "aqs_box_volume" "data" {
  project_id = aqs_project.vms.id
  name       = "data"
  size_gib   = 50
  box_id     = aqs_box.web.id
}
