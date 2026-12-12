resource "aqs_load_balancer" "web" {
  project_id       = aqs_project.shop.id
  name             = "web"
  algorithm        = "least_conn"
  healthcheck_path = "/healthz"

  targets = [
    { container_id = aqs_container.web_a.id, port = 80 },
    { container_id = aqs_container.web_b.id, port = 80 },
  ]
}
