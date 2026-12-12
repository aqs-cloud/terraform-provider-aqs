data "aqs_regions" "all" {}

# One project across every region, with one bill.
resource "aqs_global_project" "shop" {
  name = "shop"
}

# The project's containers in the first region.
resource "aqs_project" "shop" {
  global_project_id = aqs_global_project.shop.id
  region_id         = data.aqs_regions.all.regions[0].id
}

resource "aqs_container" "web" {
  project_id = aqs_project.shop.id
  name       = "web"
  image      = "nginx:1.29"
  cpu        = 0.5
  memory_mb  = 512
  ports      = [{ protocol = "http", container_port = 80 }]
}

# Gives the container a public HTTPS address.
resource "aqs_container_endpoint" "web" {
  project_id   = aqs_project.shop.id
  container_id = aqs_container.web.id
  port         = 80
}

output "url" {
  value = aqs_container_endpoint.web.url
}
