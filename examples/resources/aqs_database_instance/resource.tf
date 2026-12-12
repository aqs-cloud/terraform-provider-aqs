resource "aqs_database_instance" "main" {
  project_id          = aqs_project.data.id
  name                = "main"
  engine              = "postgresql"
  cpu                 = 1
  memory_mib          = 2048
  storage_gib         = 20
  deletion_protection = true
}

output "database_host" {
  value = aqs_database_instance.main.host
}
