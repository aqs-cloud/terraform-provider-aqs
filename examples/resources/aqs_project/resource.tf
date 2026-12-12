# A project for containers and volumes.
resource "aqs_project" "shop" {
  name      = "shop"
  region_id = "reg_kgl1"
}

# A project for managed databases.
resource "aqs_project" "data" {
  name            = "shop-data"
  region_id       = "reg_kgl1"
  type            = "managed"
  managed_service = "database"
}
