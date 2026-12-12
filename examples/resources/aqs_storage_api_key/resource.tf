resource "aqs_storage_api_key" "uploader" {
  project_id      = aqs_project.files.id
  name            = "uploader"
  bucket          = aqs_storage_bucket.uploads.name
  expires_in_days = 90
}
