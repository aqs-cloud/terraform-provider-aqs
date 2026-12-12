# An S3 key that can only read and write one bucket.
resource "aqs_storage_access_key" "app" {
  project_id = aqs_project.files.id
  name       = "shop-app"
  bucket     = aqs_storage_bucket.uploads.name
}

output "s3_access_key" {
  value = aqs_storage_access_key.app.access_key
}

output "s3_secret_key" {
  value     = aqs_storage_access_key.app.secret_key
  sensitive = true
}
