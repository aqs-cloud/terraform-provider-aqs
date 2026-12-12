# Move the database to the newest release of the version it runs:
#   terraform apply -invoke=action.aqs_managed_instance_upgrade.main
action "aqs_managed_instance_upgrade" "main" {
  config {
    project_id  = aqs_project.data.id
    instance_id = aqs_database_instance.main.id
  }
}
