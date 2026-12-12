action "aqs_box_reboot" "web" {
  config {
    project_id = aqs_project.vms.id
    box_id     = aqs_box.web.id
  }
}

# Reboot the Box whenever its configuration file changes ...
resource "terraform_data" "web_config" {
  input = filesha256("${path.module}/app.conf")

  lifecycle {
    action_trigger {
      events  = [after_update]
      actions = [action.aqs_box_reboot.web]
    }
  }
}

# ... or reboot it by hand:
#   terraform apply -invoke=action.aqs_box_reboot.web
