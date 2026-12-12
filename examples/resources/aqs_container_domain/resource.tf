resource "aqs_domain" "shop" {
  domain_name = "shop.example.com"
}

# The domain must be verified first: create the TXT record from
# aqs_domain.shop.verification_host and verification_token, and point the
# domain at aqs_domain.shop.cname_target.
resource "aqs_container_domain" "shop" {
  project_id   = aqs_project.shop.id
  container_id = aqs_container.web.id
  domain_id    = aqs_domain.shop.id
  port         = 80
}
