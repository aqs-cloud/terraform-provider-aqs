# Recommended: a project in a global project. Its name is the global
# project's, and AQS Cloud deletes it with the emptied global project.
resource "aqs_global_project" "shop" {
  name = "shop"
}

resource "aqs_project" "shop" {
  global_project_id = aqs_global_project.shop.id
  region_id         = "reg_kgl1"
}

# A classic single-region project for containers and volumes.
resource "aqs_project" "legacy" {
  name      = "legacy"
  region_id = "reg_kgl1"
}

# A classic project for managed databases.
resource "aqs_project" "data" {
  name            = "legacy-data"
  region_id       = "reg_kgl1"
  type            = "managed"
  managed_service = "database"
}
