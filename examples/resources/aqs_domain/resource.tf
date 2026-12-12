resource "aqs_domain" "shop" {
  domain_name = "shop.example.com"
}

# Create this TXT record at your DNS host to verify the domain.
output "verification_record" {
  value = {
    name  = aqs_domain.shop.verification_host
    type  = "TXT"
    value = aqs_domain.shop.verification_token
  }
}
