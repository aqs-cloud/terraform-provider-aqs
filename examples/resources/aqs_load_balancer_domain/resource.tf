# Without domain_name, AQS Cloud generates a free hostname on its own domain.
resource "aqs_load_balancer_domain" "web" {
  project_id       = aqs_project.shop.id
  load_balancer_id = aqs_load_balancer.web.id
}

output "url" {
  value = aqs_load_balancer_domain.web.url
}
