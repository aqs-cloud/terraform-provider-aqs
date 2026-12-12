resource "aqs_volume" "uploads" {
  project_id = aqs_project.shop.id
  name       = "uploads"
  size_gb    = 10
}
