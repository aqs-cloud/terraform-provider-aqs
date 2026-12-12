resource "aqs_project" "files" {
  name      = "files"
  region_id = "reg_kgl1"
  type      = "storage"
}

resource "aqs_storage_bucket" "uploads" {
  project_id = aqs_project.files.id
  name       = "shop-uploads"
  versioning = "enabled"
}
