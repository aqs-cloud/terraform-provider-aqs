resource "aqs_realtime_app" "shop" {
  project_id      = aqs_project.realtime.id
  server_id       = aqs_realtime_server.events.id
  name            = "shop"
  allowed_origins = ["https://shop.example.com"]
  client_events   = true
}

output "realtime_key" {
  value = aqs_realtime_app.shop.key
}

output "realtime_secret" {
  value     = aqs_realtime_app.shop.secret
  sensitive = true
}
