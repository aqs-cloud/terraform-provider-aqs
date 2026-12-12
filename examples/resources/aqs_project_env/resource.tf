resource "aqs_project_env" "shop" {
  project_id = aqs_project.shop.id

  variables = {
    LOG_LEVEL = "info"
  }

  secret_variables = {
    SESSION_KEY = var.session_key
  }
}
