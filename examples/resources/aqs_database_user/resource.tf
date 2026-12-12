resource "aqs_database_user" "app" {
  project_id  = aqs_project.data.id
  instance_id = aqs_database_instance.main.id
  name        = "app"
  preset      = "read_write"
  databases   = [aqs_database_instance.main.default_database_name]
}

output "app_password" {
  value     = aqs_database_user.app.password
  sensitive = true
}
