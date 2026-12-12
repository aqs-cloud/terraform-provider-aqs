resource "aqs_container" "web" {
  project_id = aqs_project.shop.id
  name       = "web"
  image      = "nginx:1.29"
  cpu        = 0.5
  memory_mb  = 512

  env = {
    PORT = "80"
  }

  secret_env = {
    API_KEY = var.api_key
  }

  ports = [
    { protocol = "http", container_port = 80 },
  ]

  volumes = [
    { volume_id = aqs_volume.uploads.id, mount_path = "/usr/share/nginx/html/uploads" },
  ]
}
