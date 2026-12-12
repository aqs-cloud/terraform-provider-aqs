# https://<name>.cell.<region>.aqscloud.online in front of the container's port 80.
resource "aqs_container_endpoint" "web" {
  project_id   = aqs_project.shop.id
  container_id = aqs_container.web.id
  port         = 80
}

output "url" {
  value = aqs_container_endpoint.web.url
}

# A raw TCP port on a public address.
resource "aqs_container_endpoint" "redis" {
  project_id   = aqs_project.shop.id
  container_id = aqs_container.redis.id
  port         = 6379
  protocol     = "tcp"
}
