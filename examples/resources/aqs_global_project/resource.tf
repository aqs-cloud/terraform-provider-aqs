# One project across every region.
resource "aqs_global_project" "shop" {
  name = "shop"
}

# Its regional project for containers and volumes in Kigali.
resource "aqs_project" "shop_kgl" {
  global_project_id = aqs_global_project.shop.id
  region_id         = "reg_kgl1"
}

# Its managed databases; AQS Cloud places them.
resource "aqs_project" "shop_data" {
  global_project_id = aqs_global_project.shop.id
  type              = "managed"
  managed_service   = "database"
  region_id         = "reg_kgl1"
}
